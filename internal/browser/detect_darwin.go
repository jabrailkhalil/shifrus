//go:build darwin

package browser

import (
	"os"
	"path/filepath"
)

func applicationRoots() []string {
	roots := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) && filepath.Clean(home) == home {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	return roots
}

func Detect() []Browser { return detectMac(applicationRoots(), readMacInfo) }

func platformAvailable(b Browser) bool {
	// Available also supports standalone binaries. Browser launches on Mac
	// are restricted to the application bundles actually detected above.
	return appBundlePath(b.Path) == "" || verifyMacBrowser(b, applicationRoots(), readMacInfo)
}
