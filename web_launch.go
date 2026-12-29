package main

import (
	"net/http"
	"time"

	"shifrus/internal/browser"
)

func (a *appState) serveWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	req, err := readBrowserRequest(w, r)
	if err != nil || req.BrowserID == "" || req.Action != "" || req.Language != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	b, found := a.findBrowser(req.BrowserID)
	if !found || !browser.WebSupported(b) || !browser.Available(b) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing"})
		return
	}
	proc, err := browser.LaunchWeb(b)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "launch"})
		return
	}
	done := make(chan error, 1)
	go func() { done <- proc.Wait() }()
	status := "sent"
	select {
	case <-time.After(700 * time.Millisecond):
	case <-r.Context().Done():
		return
	case err := <-done:
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "launch"})
			return
		}
		status = "existing"
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": status})
}
