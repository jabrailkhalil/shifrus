package main

import (
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"

	"shifrus/internal/browser"
)

const firefoxSetupPage = "about:debugging#/runtime/this-firefox"

// Use Firefox's own normal profile selection and UI. Never accept a command,
// executable, profile, extension or arbitrary URL from the panel.
func setupBrowser(b browser.Browser) bool {
	return !b.Custom && (b.ID == "firefox" || b.ID == "firefox-esr") && strings.EqualFold(filepath.Base(b.Path), "firefox.exe") && browser.Available(b)
}
func (a *appState) openSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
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
			if cmd.Start() == nil {
				go func() { _ = cmd.Wait() }()
				w.WriteHeader(204)
				return
			}
		}
	case "features":
		// Merely opens the Windows feature picker. Installation and restart
		// are always controlled by Windows and the user.
		if openPrivacySetting(browser.SystemDLL("OptionalFeatures.exe").Name) {
			w.WriteHeader(204)
			return
		}
	case "claude":
		if openPrivacySetting("https://claude.ai/settings/data-privacy-controls") {
			w.WriteHeader(204)
			return
		}
	case "releases":
		if openPrivacySetting("https://github.com/jabrailkhalil/shifrus/releases") {
			w.WriteHeader(204)
			return
		}
	}
	http.Error(w, "unavailable", 400)
}
