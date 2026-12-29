//go:build windows

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestBrowserWindowPathsAreCatalogOnly(t *testing.T) {
	list := []Browser{
		{ID: "chrome", Path: "C:\\Applications\\chrome.exe"},
		{ID: "cent", Path: "D:\\Portable\\chrome.exe"},
	}
	for path, want := range map[string]string{
		"c:\\applications\\CHROME.EXE": "chrome",
		"D:\\PORTABLE\\chrome.exe":     "cent",
		"chrome.exe":                   "", "D:\\Other\\chrome.exe": "",
		"C:\\Applications\\chrome.exe --incognito": "",
	} {
		if got := catalogID(list, path); got != want {
			t.Fatalf("path %q yielded %q, want %q", path, got, want)
		}
	}
}

func TestBrowserProcessPathByPID(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	if id := processBrowser([]Browser{{ID: "fixture", Path: exe}}, uint32(os.Getpid()), buf); id != "fixture" {
		t.Fatal("known process was not matched")
	}
	if id := processBrowser([]Browser{{ID: "fixture", Path: exe + ".other"}}, uint32(os.Getpid()), buf); id != "" {
		t.Fatal("unknown process was accepted")
	}
}

func TestPrivateFirefoxLockDoesNotOpenSecondWindow(t *testing.T) {
	dir := t.TempDir()
	path, _ := syscall.UTF16PtrFromString(filepath.Join(dir, "parent.lock"))
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	if !errors.Is(checkPrivate("firefox", dir), ErrPrivateBusy) {
		t.Fatal("busy profile was not detected")
	}
}
