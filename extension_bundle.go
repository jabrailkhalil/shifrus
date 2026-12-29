package main

import (
	"bytes"
	"embed"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"shifrus/internal/browser"
)

// Only the reviewed runtime files and their notices can be exported.
//
//go:embed firefox/manifest.json extension/*.js extension/manifest.json extension/popup.css extension/popup.html extension/icon.png extension/*.txt extension/aliases.dat
var tabExtension embed.FS
var exportLock sync.Mutex

// Use a stable path so reloading the same unpacked add-on retains its ID.
// A modified folder may be in use. Do not silently overwrite it or ask the
// user to install its contents as a trusted extension.
func prepareExtension(root string) (string, error) { return prepareFor(root, "chromium") }

func bundlePath(name, format string) string {
	if name == "manifest.json" && format == "firefox" {
		return "firefox/manifest.json"
	}
	return "extension/" + name
}
func prepareFor(root, format string) (string, error) {
	if format != "" && format != "chromium" && format != "firefox" {
		return "", os.ErrInvalid
	}
	exportLock.Lock()
	defer exportLock.Unlock()
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	entries, err := tabExtension.ReadDir("extension")
	if err != nil {
		return "", err
	}
	folder := "extension-1.1.8"
	if format == "firefox" {
		folder = "extension-firefox-1.1.8"
	}
	dst := filepath.Join(root, folder)
	if info, e := os.Lstat(dst); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", os.ErrExist
		}
		onDisk, err := os.ReadDir(dst)
		if err != nil || len(onDisk) != len(entries) {
			return "", os.ErrExist
		}
		for _, entry := range entries {
			file := filepath.Join(dst, entry.Name())
			original, err := tabExtension.ReadFile(bundlePath(entry.Name(), format))
			if err != nil {
				return "", err
			}
			stat, err := os.Lstat(file)
			if err != nil || !stat.Mode().IsRegular() || stat.Size() != int64(len(original)) {
				return "", os.ErrExist
			}
			existing, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(existing, original) {
				return "", os.ErrExist
			}
		}
		return dst, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return "", e
	}
	stage, err := os.MkdirTemp(root, ".export-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for _, entry := range entries {
		data, err := tabExtension.ReadFile(bundlePath(entry.Name(), format))
		if err != nil {
			return "", err
		}
		if err = os.WriteFile(filepath.Join(stage, entry.Name()), data, 0600); err != nil {
			return "", err
		}
	}
	if err = os.Rename(stage, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func exportExtension(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dir, err := prepareFor(browser.DataDir(), r.URL.Query().Get("format"))
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "export"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"directory": dir})
}
