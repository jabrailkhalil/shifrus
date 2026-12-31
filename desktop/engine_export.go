package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var browserRelease fs.FS

// Extract only archives embedded at build time. Validate every relative
// member before creating directories. Reject Windows aliases and symlinks.
func releasePayload(target, format string) (string, []string, func(string) ([]byte, error), error) {
	filename := "bundles/Chrome.zip"
	if target == "firefox" {
		filename = "bundles/Firefox.zip"
	}
	raw, err := fs.ReadFile(browserRelease, filename)
	if err != nil {
		return "", nil, nil, err
	}
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", nil, nil, err
	}
	names := make([]string, 0, len(r.File))
	known := map[string]bool{}
	var total uint64
	for _, f := range r.File {
		name := f.Name
		key := strings.ToLower(name)
		if !fs.ValidPath(name) || !filepath.IsLocal(name) || !f.Mode().IsRegular() || strings.ContainsAny(name, "\\:") || known[key] || f.UncompressedSize64 > 160<<20-total {
			return "", nil, nil, os.ErrInvalid
		}
		for _, part := range strings.Split(name, "/") {
			if strings.TrimRight(part, ". ") != part {
				return "", nil, nil, os.ErrInvalid
			}
		}
		total += f.UncompressedSize64
		names = append(names, name)
		known[key] = true
	}
	m, err := fs.ReadFile(r, "manifest.json")
	if err != nil {
		return "", nil, nil, err
	}
	v, err := checkBundledManifest(m, target == "firefox")
	if err != nil || !known["shifrus-notice.txt"] || !known["dashboard.html"] || !known["license.txt"] {
		return "", nil, nil, os.ErrInvalid
	}
	if format == "firefox-zip" {
		return v, []string{"Shifrus.zip"}, func(string) ([]byte, error) { return raw, nil }, nil
	}
	return v, names, func(name string) ([]byte, error) { return fs.ReadFile(r, name) }, nil
}

// Compare the entire exported tree, including directories, before reuse.
// An old or edited folder is never replaced in place.
func validateExport(root string, names []string, picker bool) error {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = false
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			allowed[filepath.ToSlash(dir)] = true
		}
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		dir, ok := allowed[filepath.ToSlash(rel)]
		if picker && rel == ".DS_Store" {
			ok = true
		}
		if !ok || d.Type()&os.ModeSymlink != 0 || d.IsDir() != dir {
			return os.ErrExist
		}
		if !dir {
			st, err := d.Info()
			if err != nil || !st.Mode().IsRegular() {
				return os.ErrExist
			}
		}
		return nil
	})
}
