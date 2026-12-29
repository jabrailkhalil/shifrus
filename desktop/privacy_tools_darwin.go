package main

import (
	"context"
	"net/http"
	"os/exec"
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
