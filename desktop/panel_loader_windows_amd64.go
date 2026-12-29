package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

// Microsoft.Web.WebView2 1.0.4402.50, build/native/x64/WebView2Loader.dll.
// The signed loader is part of the executable. No runtime download is made.
//
//go:embed assets/WebView2Loader.dll
var panelLoader []byte

const panelLoaderSHA256 = "aab9cedc175f7c4173a864e4d8b5708ccde7a2bd5fd07ea7365e85944e6aaff3"

var panelKernel = browser.SystemDLL("kernel32.dll")

func verifiedLoader(data []byte) bool {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]) == panelLoaderSHA256
}

func panelFolder() string {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) || len(filepath.VolumeName(root)) != 2 {
		return ""
	}
	return filepath.Join(root, "shifrus")
}

// Keep this directory private to the current user's local profile. A junction,
// symlink, network location or damaged file causes normal browser fallback.
func localPanelDir(path string) bool {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 {
		return false
	}
	if os.MkdirAll(path, 0700) != nil {
		return false
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attr, err := syscall.GetFileAttributes(ptr)
	return err == nil && attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 && attr&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
}

// Never replace an unexpected file. Reopen with sharing restricted to readers,
// then check the actual on-disk bytes before loading by absolute path.
func openPanelLoader(root string) (*os.File, error) {
	dir := filepath.Join(root, "webview2-"+panelLoaderSHA256[:16])
	if root == "" || !localPanelDir(root) || !localPanelDir(dir) || !verifiedLoader(panelLoader) {
		return nil, os.ErrInvalid
	}
	path := filepath.Join(dir, "WebView2Loader.dll")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = file.Write(panelLoader)
		closeErr := file.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if !os.IsExist(err) {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	locked := os.NewFile(uintptr(h), path)
	var fi syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(h, &fi) != nil || fi.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		locked.Close()
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(locked, int64(len(panelLoader))+1))
	if err != nil || !verifiedLoader(data) {
		locked.Close()
		return nil, os.ErrInvalid
	}
	return locked, nil
}

// Keep the Microsoft loader loaded for the life of the process. A WebView2
// completion callback on a closing window can outlive that window.
var createPanelEnvironment = sync.OnceValue(func() uintptr {
	file, err := openPanelLoader(panelFolder())
	if err != nil {
		return 0
	}
	defer file.Close()
	path := file.Name()
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), "WebView2Loader.dll") {
		return 0
	}
	name, _ := syscall.UTF16PtrFromString(path)
	// LOAD_LIBRARY_SEARCH_SYSTEM32. Never look in the working or download directory.
	dll, _, _ := panelKernel.NewProc("LoadLibraryExW").Call(uintptr(unsafe.Pointer(name)), 0, 0x800)
	if dll == 0 {
		return 0
	}
	proc, err := syscall.GetProcAddress(syscall.Handle(dll), "CreateCoreWebView2EnvironmentWithOptions")
	if err != nil {
		syscall.FreeLibrary(syscall.Handle(dll))
		return 0
	}
	return proc
})
