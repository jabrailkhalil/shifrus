package main

import (
	"errors"
	"net/http"

	"shifrus/internal/browser"
)

// Local profiles belong to the browser. Closing the panel never kills a
// user's tabs. Live IP sync is a separate explicit action.
func (a *appState) serveLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	req, err := readBrowserRequest(w, r)
	if err != nil || req.BrowserID == "" || (req.Action != "" && req.Action != "private" && req.Action != "privateSite") {
		writeJSON(w, http.StatusBadRequest, a.snapshot())
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.mu.RLock()
	busy := a.runningBrowserID != ""
	a.mu.RUnlock()
	if busy {
		writeJSON(w, http.StatusConflict, a.snapshot())
		return
	}
	b, ok := a.findBrowser(req.BrowserID)
	if !ok || !browser.Available(b) {
		a.setError("missing")
		writeJSON(w, http.StatusBadRequest, a.snapshot())
		return
	}
	a.clearPreview()
	launch := browser.LaunchLocal
	if req.Action == "private" {
		launch = browser.LaunchPrivate
	} else if req.Action == "privateSite" {
		launch = browser.LaunchPrivateSite
	}
	proc, err := launch(b)
	if err != nil {
		switch {
		case errors.Is(err, browser.ErrPrivateBusy):
			a.setError("privateBusy")
		case errors.Is(err, browser.ErrPrivateDisabled):
			a.setError("privateDisabled")
		case errors.Is(err, browser.ErrPrivateUnsupported):
			a.setError("privateUnsupported")
		default:
			a.setError("localFailed")
		}
		writeJSON(w, http.StatusBadRequest, a.snapshot())
		return
	}
	go func() { _ = proc.Wait() }()
	a.setError("")
	writeJSON(w, http.StatusOK, a.snapshot())
}
