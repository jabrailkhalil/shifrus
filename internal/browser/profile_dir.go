package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Browser IDs are opaque profile names, never paths. The executable is
// selected separately and no directory from a browser's own profile registry
// is used as the root of a Shifrus profile.
func validProfileID(id string) bool {
	if !filepath.IsLocal(id) || id == "." || id == ".." || len(id) > 128 || strings.TrimRight(id, " .") != id {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func profileDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !utf8.ValidString(path) || strings.ContainsAny(path, "\x00\r\n") {
		return os.ErrInvalid
	}
	// /var and /tmp are standard aliases in Apple's sealed filesystem.
	// Permit only these exact system mappings, not arbitrary linked parents.
	if runtime.GOOS == "darwin" && (path == "/var" || path == "/tmp") {
		if target, err := filepath.EvalSymlinks(path); err == nil && target == "/private"+path {
			return nil
		}
	}
	parent := filepath.Dir(path)
	if path == parent {
		return nil
	}
	if err := profileDirectory(parent); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err = os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return os.ErrInvalid
	}
	return nil
}

func validProfileFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !trustedProfileFile(info) {
		return os.ErrInvalid
	}
	return nil
}

func prepareProfile(dir string, firefox bool) error {
	if err := profileDirectory(dir); err != nil {
		return err
	}
	if err := trustedProfileDir(dir); err != nil {
		return err
	}
	if firefox {
		for _, name := range []string{"prefs.js", "user.js"} {
			if err := validProfileFile(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range []string{"First Run", "Local State"} {
		if err := validProfileFile(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	folder := filepath.Join(dir, "Default")
	if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		if err := profileDirectory(folder); err != nil {
			return err
		}
		if err := trustedProfileDir(folder); err != nil {
			return err
		}
		for _, name := range []string{"Preferences", "Secure Preferences"} {
			if err := validProfileFile(filepath.Join(folder, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Creating Chromium's first-run sentinel must not truncate a symlink target.
func markFirstRunDone(dir string) error {
	path := filepath.Join(dir, "First Run")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return validProfileFile(path)
	}
	if err != nil {
		return err
	}
	return f.Close()
}
