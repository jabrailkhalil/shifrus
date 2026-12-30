//go:build windows || darwin

package main

import (
	"net/http"
	"os/exec"
	"path/filepath"

	"shifrus/internal/browser"
)

const firefoxSetupPage = "about:debugging#/runtime/this-firefox"

// Use Firefox's own normal profile selection and UI. Never accept a command,
// executable, profile, extension or arbitrary URL from the panel.
func setupBrowser(b browser.Browser) bool {
	return !b.Custom && (b.ID == "firefox" || b.ID == "firefox-esr") && isFirefoxProcess(b.Path) && browser.Available(b)
}

func setupCommand(cmd *exec.Cmd) bool {
	if cmd.Start() != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}

func (a *appState) openSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	switch r.URL.RawQuery {
	case "firefox":
		a.mu.RLock()
		catalog := append([]browser.Browser(nil), a.browsers...)
		preferred := a.selectedBrowserID
		a.mu.RUnlock()
		var target string
		for _, b := range catalog {
			if setupBrowser(b) && (target == "" || b.ID == preferred) {
				target = b.Path
			}
		}
		if target != "" {
			cmd := exec.Command(target, "-new-tab", firefoxSetupPage)
			if setupCommand(cmd) {
				w.WriteHeader(204)
				return
			}
		}
	case "extension-folder", "chromium-folder", "firefox-folder":
		// Re-check the exact packaged files before selecting them in the
		// native file manager. Never accept paths or filenames from the UI.
		format := map[string]string{
			"extension-folder": "firefox-zip",
			"chromium-folder":  "chromium",
			"firefox-folder":   "firefox",
		}[r.URL.RawQuery]
		path, err := prepareFor(browser.DataDir(), format)
		if format == "firefox-zip" {
			path = filepath.Join(path, "Shifrus.zip")
		}
		if err == nil && revealPreparedItem(path) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case "features":
		if openSetupFeatures() {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case "claude":
		if openSetupURL("https://claude.ai/settings/data-privacy-controls") {
			w.WriteHeader(204)
			return
		}
	case "releases":
		if openSetupURL("https://github.com/jabrailkhalil/shifrus/releases") {
			w.WriteHeader(204)
			return
		}
	}
	http.Error(w, "unavailable", 400)
}
