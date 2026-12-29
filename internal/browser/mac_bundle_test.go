package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func mockMacBrowser(t *testing.T, root, app, exec string) (string, string) {
	t.Helper()
	contents := filepath.Join(root, app+".app", "Contents")
	exe := filepath.Join(contents, "MacOS", exec)
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("browser fixture, never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(contents, "Info.plist")
	if err := os.WriteFile(path, []byte("metadata fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return path, exe
}

func TestMacBundleCandidatesUseBothRootsAndSeparateIDs(t *testing.T) {
	root := t.TempDir()
	global := filepath.Join(root, "Applications")
	user := filepath.Join(root, "user", "Applications")
	roots := []string{global, user}
	firefox, program := mockMacBrowser(t, global, "Firefox", "firefox")
	other, _ := mockMacBrowser(t, user, "Firefox", "firefox")
	extended, esr := mockMacBrowser(t, user, "Firefox ESR", "firefox-bin")
	wrong, _ := mockMacBrowser(t, global, "Google Chrome", "Google Chrome")
	chrome, google := mockMacBrowser(t, user, "Google Chrome", "Google Chrome")
	data := map[string]macInfo{
		firefox:  {"org.mozilla.firefox", "firefox", "APPL"},
		other:    {"org.mozilla.firefox", "firefox", "APPL"},
		extended: {"org.mozilla.firefox", "firefox-bin", "APPL"},
		wrong:    {"org.example.unrelated", "Google Chrome", "APPL"},
		chrome:   {"com.google.Chrome", "Google Chrome", "APPL"},
	}
	reader := func(path string) (macInfo, error) { return data[path], nil }
	list := detectMac(roots, reader)
	if len(list) != 3 || list[0].Path != program || list[1].Path != esr || list[2].Path != google || !list[1].Firefox() || list[1].ID == list[0].ID {
		t.Fatalf("duplicate or misidentified bundle: %+v", list)
	}
	for _, browser := range list {
		if !verifyMacBrowser(browser, roots, reader) {
			t.Fatalf("invalid %v", browser)
		}
	}
	if verifyMacBrowser(list[2], []string{global}, reader) {
		t.Fatal("allowed bundle outside scanned roots")
	}
	for _, bad := range []macInfo{
		{"com.google.Chrome", "../Google Chrome", "APPL"},
		{"com.google.Chrome", "Google Chrome", "BNDL"},
		{"com.google.Chrome", "firefox", "APPL"},
		{"org.mozilla.firefox", "Google Chrome", "APPL"},
	} {
		data[chrome] = bad
		if verifyMacBrowser(list[2], roots, reader) || len(detectMac(roots, reader)) != 2 {
			t.Fatalf("accepted replacement metadata: %+v", bad)
		}
	}
}

func TestMacLaunchRejectsMovedOrLinkedApplication(t *testing.T) {
	root := t.TempDir()
	path, exe := mockMacBrowser(t, root, "Firefox", "firefox")
	read := func(string) (macInfo, error) { return macInfo{"org.mozilla.firefox", "firefox", "APPL"}, nil }
	roots := []string{root}
	b := Browser{ID: "firefox", Path: exe}
	if !verifyMacBrowser(b, roots, read) {
		t.Fatal("setup failed")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(exe, 0600); err != nil {
			t.Fatal(err)
		}
		if verifyMacBrowser(b, roots, read) {
			t.Fatal("accepted non-executable browser")
		}
		if err := os.Chmod(exe, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if verifyMacBrowser(b, roots, read) {
		t.Fatal("missing Info.plist")
	}
	if err := os.Symlink(path+".old", path); err != nil {
		t.Skip("links unavailable", err)
	}
	if verifyMacBrowser(b, roots, read) {
		t.Fatal("linked Info.plist")
	}
}

func TestMacMetadataChangeDuringScan(t *testing.T) {
	root := t.TempDir()
	path, _ := mockMacBrowser(t, root, "Firefox", "firefox")
	read := func(string) (macInfo, error) {
		if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		return macInfo{"org.mozilla.firefox", "firefox", "APPL"}, nil
	}
	if list := detectMac([]string{root}, read); len(list) != 0 {
		t.Fatal(list)
	}
}
