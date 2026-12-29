package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"shifrus/extension"
	"shifrus/internal/browser"
)

var tabExtension = extension.Files
var exportLock sync.Mutex

// Use a stable path so reloading the same unpacked add-on retains its ID.
// A modified folder may be in use. Do not silently overwrite it or ask the
// user to install its contents as a trusted extension.
func prepareExtension(root string) (string, error) { return prepareFor(root, "chromium") }

func bundlePath(name, format string) string {
	if name == "manifest.json" && format == "firefox" {
		return "firefox/manifest.json"
	}
	return "src/" + name
}

// A single ZIP gives the Firefox file picker one unambiguous choice. Build
// it only on request, from the embedded Firefox payload, never a user folder.
func firefoxPickerZip(names []string) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		data, err := tabExtension.ReadFile(bundlePath(name, "firefox"))
		if err != nil {
			return nil, err
		}
		entry, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func prepareFor(root, format string) (string, error) {
	if format != "" && format != "chromium" && format != "firefox" && format != "firefox-zip" {
		return "", os.ErrInvalid
	}
	exportLock.Lock()
	defer exportLock.Unlock()
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	entries, err := tabExtension.ReadDir("src")
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	read := func(name string) ([]byte, error) { return tabExtension.ReadFile(bundlePath(name, format)) }
	folder := "extension-1.4.7"
	if format == "firefox" {
		folder = "extension-firefox-1.4.7"
	} else if format == "firefox-zip" {
		folder = "Firefox-1.4.7"
		payload, err := firefoxPickerZip(names)
		if err != nil {
			return "", err
		}
		names = []string{"Shifrus.zip"}
		read = func(string) ([]byte, error) { return payload, nil }
	}
	dst := filepath.Join(root, folder)
	if info, e := os.Lstat(dst); e == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", os.ErrExist
		}
		onDisk, err := os.ReadDir(dst)
		if err != nil || len(onDisk) != len(names) {
			return "", os.ErrExist
		}
		for _, name := range names {
			file := filepath.Join(dst, name)
			original, err := read(name)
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
	for _, name := range names {
		data, err := read(name)
		if err != nil {
			return "", err
		}
		if err = os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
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
