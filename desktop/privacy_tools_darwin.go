package main

import (
	"context"
	"net/http"
	"os/exec"
	"time"
)

const securityPane = "x-apple.systempreferences:com.apple.preference.security"

var macSettings = map[string]string{
	"camera":      securityPane + "?Privacy_Camera",
	"mic":         securityPane + "?Privacy_Microphone",
	"location":    securityPane + "?Privacy_LocationServices",
	"files":       securityPane + "?Privacy_FilesAndFolders",
	"diagnostics": securityPane + "?Privacy_Diagnostics",
	"capture":     securityPane + "?Privacy_ScreenCapture",
	"general":     securityPane + "?Privacy_Advertising",
	"security":    securityPane + "?Privacy",
}

func sandboxLauncher() bool { return false }

func openPrivacySetting(uri string) bool {
	for _, target := range macSettings {
		if uri == target {
			return exec.Command("/usr/bin/open", target).Run() == nil
		}
	}
	return false
}

// Launch only the system browser. No URL, profile, file or command comes from the panel.
func safariAction(run func(*exec.Cmd) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 ||
			r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if run(exec.CommandContext(ctx, "/usr/bin/open", "-b", "com.apple.Safari")) != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func registerPrivacyTools(_ context.Context, mux *http.ServeMux, app *appState) func() {
	settings := newControls()
	shield := &shieldService{read: readSystemShield, apply: requestSystemShield, controls: settings}
	basic := &basicProtection{settings, shield}
	gate := &exitGate{}
	firefox := newFirefoxBridge()
	mux.Handle("/api/login", gate.guard(loginForCurrentUser()))
	mux.Handle("/api/firefox", gate.guard(firefox))
	mux.Handle("/api/setup", gate.guard(http.HandlerFunc(app.openSetup)))
	mux.Handle("/api/privacy/controls", gate.guard(settings))
	mux.Handle("/api/privacy/shield", gate.guard(shield))
	mux.Handle("/api/privacy/audit", gate.guard(http.HandlerFunc(shield.audit)))
	mux.Handle("/api/privacy/basic", gate.guard(basic))
	if smokeUI {
		return func() {}
	}
	mux.Handle("/api/privacy/safari", gate.guard(safariAction((*exec.Cmd).Run)))
	if app.startInTray {
		basic.run(context.Background(), basicRequest{Action: "status"})
	}
	stopBrowser := beginFirefoxSession()
	app.quitProtection = func(ctx context.Context) bool {
		if !gate.finish(ctx, basic, confirmExitFailure) {
			return false
		}
		stopBrowser()
		firefox.waitForRelease()
		return true
	}
	return stopBrowser
}
