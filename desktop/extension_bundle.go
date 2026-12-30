package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"shifrus/extension"
	"shifrus/internal/browser"
)

var tabExtension = extension.Files
var exportLock sync.Mutex

const (
	firefoxHostName  = "dev.clickn.shifrus"
	firefoxExtension = "shifrus@clickn.dev"
)

var bundleVersion = regexp.MustCompile("^[0-9]+([.][0-9]+){1,3}$")

// Keep export paths stable per version, and reject a mismatched native
// messaging client before showing a folder to the user.
func checkBundledManifest(data []byte, firefox bool) (string, error) {
	var m struct {
		Manifest    int `json:"manifest_version"`
		Name        string
		Version     string
		Permissions []string
		Browser     struct {
			Gecko struct{ ID string }
		} `json:"browser_specific_settings"`
	}
	if json.Unmarshal(data, &m) != nil || m.Manifest != 3 || m.Name != "Shifrus" ||
		len(m.Version) > 32 || !bundleVersion.MatchString(m.Version) ||
		slices.Contains(m.Permissions, "nativeMessaging") != firefox ||
		firefox && (m.Browser.Gecko.ID != firefoxExtension || !slices.Contains(m.Permissions, "privacy")) {
		return "", os.ErrInvalid
	}
	return m.Version, nil
}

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
	if !filepath.IsAbs(root) || filepath.Clean(root) != root ||
		(format != "" && format != "chromium" && format != "firefox" && format != "firefox-zip") {
		return "", os.ErrInvalid
	}
	firefox := format == "firefox" || format == "firefox-zip"
	target := "chromium"
	if firefox {
		target = "firefox"
	}
	manifest, err := tabExtension.ReadFile(bundlePath("manifest.json", target))
	if err != nil {
		return "", err
	}
	version, err := checkBundledManifest(manifest, firefox)
	if err != nil {
		return "", err
	}
	exportLock.Lock()
	defer exportLock.Unlock()
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if st, e := os.Lstat(root); e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", os.ErrInvalid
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
	folder := "extension-" + version
	if format == "firefox" {
		folder = "extension-firefox-" + version
	} else if format == "firefox-zip" {
		folder = "Firefox-" + version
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
		// Revealing the archive in Finder can add this local metadata file.
		// Only the ZIP is loaded. Keep unpacked extension folders strict.
		if err == nil && format == "firefox-zip" && len(onDisk) == 2 {
			// ReadDir.Type is only a hint on some file systems. Verify the
			// actual entry without following aliases before allowing it.
			if onDisk[0].Name() == ".DS_Store" && onDisk[1].Name() == "Shifrus.zip" {
				if st, e := os.Lstat(filepath.Join(dst, ".DS_Store")); e == nil && st.Mode().IsRegular() {
					onDisk = onDisk[1:]
				}
			}
		}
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
	if r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	switch r.URL.RawQuery {
	case "", "format=chromium", "format=firefox", "format=firefox-zip":
	default:
		http.Error(w, "invalid format", http.StatusBadRequest)
		return
	}
	dir, err := prepareFor(browser.DataDir(), r.URL.Query().Get("format"))
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "export"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"directory": dir})
}
