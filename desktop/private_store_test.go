package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrivateStoreBoundsAndReplacement(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data", "private")
	file := filepath.Join(dir, "test.json")
	if _, err := readPrivateFile(file, 10); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read created settings directory")
	}
	for _, value := range []string{"private browser path", "new"} {
		if err := writePrivateFile(file, []byte(value)); err != nil {
			t.Fatal(err)
		}
		if got, err := readPrivateFile(file, len(value)); err != nil || string(got) != value {
			t.Fatal("read back", err)
		}
		if got, err := readPrivateFile(file, len(value)-1); err == nil || got != nil {
			t.Fatal("accepted oversized settings")
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "test.json" {
		t.Fatal("unexpected saved copies", err)
	}
	if writePrivateFile(dir, []byte("rejected")) == nil {
		t.Fatal("directory accepted")
	}
	if runtime.GOOS != "windows" {
		for _, item := range []string{file, dir} {
			info, err := os.Stat(item)
			if err != nil || info.Mode().Perm()&0077 != 0 {
				t.Fatal("unexpected access", err)
			}
		}
		if err := os.Chmod(file, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := readPrivateFile(file, 100); err == nil {
			t.Fatal("accepted shared file")
		}
	}
}

func TestPrivateStoreNoLinkedUndo(t *testing.T) {
	c, store := testControls(t, 1)
	source := filepath.Join(t.TempDir(), "source.json")
	data := []byte(`{"version":1,"before":{}}`)
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(source, c.historyFile); err != nil {
		t.Skip("hard links unavailable", err)
	}
	if _, err := c.load(); err == nil {
		t.Fatal("read linked undo record")
	}
	if err := c.save(changeHistory{Version: 1, Before: map[string]int{}}); err == nil {
		t.Fatal("replaced linked record")
	}
	if result := c.run(action("limit", "ads", 1)); result.Error != "history" || store.writes != 0 {
		t.Fatal("unsafe rollback file allowed mutation")
	}
	if content, err := os.ReadFile(source); err != nil || string(content) != string(data) {
		t.Fatal("source changed", err)
	}
}

func TestPrivateStoreNoLinkedParentOrFile(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	real := filepath.Join(other, "choice.json")
	choice := browserChoice{ID: "edge", ManualPath: "test"}
	if err := choice.save(real); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "redirect")
	if err := os.Symlink(other, alias); err != nil {
		t.Skip("symlinks unavailable", err)
	}
	linked := filepath.Join(dir, "linked.json")
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(alias, "choice.json"), linked, filepath.Join(alias, "new", "settings.json")} {
		if got := readChoice(path); got != (browserChoice{}) {
			t.Fatal("read linked preferences")
		}
		if err := (browserChoice{}).save(path); err == nil {
			t.Fatal("wrote linked preferences")
		}
	}
	if got := readChoice(real); got != choice {
		t.Fatal("original preferences changed")
	}
	if _, err := os.Stat(filepath.Join(other, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created redirected directory")
	}
}

func TestPrivateStoreRejectsTrailingBrowserChoice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "choice.json")
	for _, text := range []string{`{"id":"test"}{}`, `{"id":"test"}` + strings.Repeat(" ", 256<<10)} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if got := readChoice(path); got != (browserChoice{}) {
			t.Fatal("accepted invalid browser choice")
		}
	}
}
