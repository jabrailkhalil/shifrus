package main

import (
	"os/exec"
	"path/filepath"

	"shifrus/internal/browser"
)

func openSetupFeatures() bool {
	// Open the Windows picker. Only the user can proceed with installation.
	return openPrivacySetting(browser.SystemDLL("OptionalFeatures.exe").Name)
}

func openSetupURL(url string) bool { return openPrivacySetting(url) }

func revealFirefoxZip(path string) bool {
	root := filepath.Dir(filepath.Dir(browser.SystemDLL("kernel32.dll").Name))
	return setupCommand(exec.Command(filepath.Join(root, "explorer.exe"), "/select,", path))
}
