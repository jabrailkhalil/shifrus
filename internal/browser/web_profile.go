package browser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Opening HTTPS in a dedicated browser profile avoids running a native
// desktop client. No remote control, extension, external URL parameter,
// network probe or replacement of browser security features is involved.
const webAddress = "https://claude.ai/"

func WebSupported(b Browser) bool {
	family := b.Family
	if family == "" {
		family = b.ID
	}
	switch family {
	case "firefox", "firefox-esr", "chrome", "edge", "brave", "chromium", "vivaldi":
		return filepath.IsLocal(b.ID) && filepath.Base(b.ID) == b.ID && !strings.ContainsAny(b.ID, "\\/:") && strings.TrimRight(b.ID, " .") == b.ID
	}
	return false
}

func LaunchWeb(b Browser) (*Process, error) {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return nil, os.ErrInvalid
	}
	return launchWebIn(b, filepath.Join(root, "shifrus"), startBrowserProcess)
}

func launchWebIn(b Browser, base string, start func(Browser, []string, string) (*Process, error)) (*Process, error) {
	if !WebSupported(b) {
		return nil, os.ErrInvalid
	}
	dir := filepath.Join(base, "web-profiles", "claude", b.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if b.Firefox() {
		if err := seedFirefox(dir, true); err != nil {
			return nil, err
		}
		return start(b, []string{"-no-remote", "-profile", dir, "-new-window", webAddress}, "")
	}
	// Set the initial location permission only in our dedicated profile.
	// Existing settings and per-site exceptions always belong to the user.
	folder := filepath.Join(dir, "Default")
	if err := os.MkdirAll(folder, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(folder, "Preferences"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = file.WriteString(`{"profile":{"default_content_setting_values":{"geolocation":2}}}`)
		closeErr := file.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	markFirstRunDone(dir)
	return start(b, []string{"--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check", "--disable-fre", "--disable-sync", "--new-window", webAddress}, "")
}
