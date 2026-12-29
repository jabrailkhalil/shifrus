//go:build windows

package browser

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestDialogLayout(t *testing.T) {
	var d openFileName
	size := uintptr(88)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		size = 152
	}
	if unsafe.Sizeof(d) != size {
		t.Fatalf("OPENFILENAMEW got %d expected %d", unsafe.Sizeof(d), size)
	}
	if unsafe.Sizeof(bitmapHeader{}) != 40 {
		t.Fatal("BITMAPINFOHEADER layout")
	}
}

func TestUnsupportedExecutable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chrome.exe")
	if err := os.WriteFile(path, []byte("not an EXE"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "chrome.exe", "C:chrome.exe", "\\\\example\\share\\chrome.exe", path + ":stream", filepath.Dir(path), path} {
		if _, err := Manual(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if len(IconPNG(Browser{Path: "nonexistent"})) != 0 {
		t.Fatal("unexpected icon")
	}
}

func TestWindowsVersions(t *testing.T) {
	if !versionLess("99.12.3\\opera.exe", "100.0.2\\opera.exe") || versionLess("10.2.0\\opera.exe", "10.1\\opera.exe") {
		t.Fatal("Opera version order")
	}
}

func TestInstalledWindowsBrowserMetadata(t *testing.T) {
	tested := 0
	for _, b := range Detect() {
		if b.ID != "edge" && b.ID != "chrome" {
			continue
		}
		tested++
		m, err := Manual(b.Path)
		if err != nil || m.ID == b.ID || m.Family != b.ID || !m.Custom || !Available(m) || !SameFile(m, b) {
			t.Fatalf("browser metadata %s error %v", b.ID, err)
		}
		img, err := png.Decode(bytes.NewReader(IconPNG(b)))
		if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Fatalf("icon %s %v", b.ID, err)
		}
	}
	if tested == 0 {
		t.Skip("requires Edge or Chrome")
	}
}
