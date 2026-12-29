package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shifrus/internal/browser"
)

func TestBrowserAutoPriority(t *testing.T) {
	list := []browser.Browser{{ID: "chrome"}, {ID: "edge"}, {ID: "firefox"}}
	for _, sample := range []struct {
		open                []string
		system, saved, want string
	}{
		{[]string{"firefox", "chrome"}, "edge", "chrome", "firefox"},
		{[]string{"unknown", "edge"}, "chrome", "firefox", "edge"},
		{nil, "edge", "firefox", "edge"},
		{nil, "missing", "firefox", "firefox"},
		{nil, "missing", "missing", "chrome"},
	} {
		if got := automaticBrowser(list, sample.open, sample.system, sample.saved); got != sample.want {
			t.Fatalf("%+v => %q", sample, got)
		}
	}
	if automaticBrowser(nil, []string{"unknown"}, "unknown", "unknown") != "" {
		t.Fatal("auto selected a browser not in the catalog")
	}
}

func TestBrowserAutoMigrationAndManualPin(t *testing.T) {
	if !browser.HasPicker {
		t.Skip("Windows desktop only")
	}
	path := filepath.Join(t.TempDir(), "preferences.json")
	legacy := []byte("{\"id\":\"firefox\"}")
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	var a appState
	a.initBrowsers(path, true)
	if code := a.browserAction(browserRequest{Action: "active"}); code != "" {
		t.Fatal(code)
	}
	s := a.snapshot()
	if !s.AutoBrowser || s.ActiveBrowsers == nil || (len(s.Browsers) > 0 && !catalogContains(s.Browsers, s.SelectedBrowserID)) {
		t.Fatal("no effective selection or an unrecognized choice")
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(legacy, data) {
		t.Fatal("automatic discovery persisted a window or an active browser")
	}
	if len(s.Browsers) == 0 {
		return
	}
	chosen := s.Browsers[len(s.Browsers)-1].ID
	if code := a.browserAction(browserRequest{Action: "select", BrowserID: chosen}); code != "" {
		t.Fatal(code)
	}
	var next appState
	next.initBrowsers(path, true)
	if code := next.browserAction(browserRequest{Action: "active"}); code != "" {
		t.Fatal(code)
	}
	if s := next.snapshot(); s.AutoBrowser || s.SelectedBrowserID != chosen {
		t.Fatal("active windows overrode a pinned browser")
	}
	if code := next.browserAction(browserRequest{Action: "auto"}); code != "" {
		t.Fatal(code)
	}
	var again appState
	again.initBrowsers(path, true)
	if c := readChoice(path); !again.snapshot().AutoBrowser || c.Pinned || c.ID != chosen {
		t.Fatal("returning to Auto lost the fallback")
	}
}

func TestBrowserSelectionAndPrivateAPIValidation(t *testing.T) {
	a := appState{canPick: true, choice: browserChoice{ID: "vanished", Pinned: true}, selectedBrowserID: "vanished",
		browsers: []browser.Browser{{ID: "chrome", Path: "not-a-real-browser-path"}}}
	if s := a.snapshot(); s.AutoBrowser || s.SelectedBrowserID != "" || !s.ChoiceMissing {
		t.Fatal("missing manual selection silently changed")
	}
	for _, body := range []string{"{\"action\":\"active\",\"browserId\":\"chrome\"}", "{\"action\":\"auto\",\"path\":\"xxx\"}", "{\"action\":\"auto\",\"browserId\":\"unknown\"}"} {
		w := httptest.NewRecorder()
		a.serveBrowserChoice(w, httptest.NewRequest(http.MethodPost, "/api/browsers", strings.NewReader(body)))
		if w.Code != 400 || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "not-a-real-browser-path") {
			t.Fatal("invalid auto request accepted or path exposed")
		}
	}
	for _, body := range []string{"{}", "{\"action\":\"private\",\"browserId\":\"chrome\",\"url\":\"https://example.com\"}", "{\"action\":\"private\",\"browserId\":\"unknown\"}", "{\"action\":\"private\",\"browserId\":\"chrome\"}"} {
		w := httptest.NewRecorder()
		a.serveLocal(w, httptest.NewRequest(http.MethodPost, "/api/local", strings.NewReader(body)))
		if w.Code != 400 || strings.Contains(w.Body.String(), "not-a-real-browser-path") {
			t.Fatal("invalid private request accepted or path exposed")
		}
	}
	a.runningBrowserID = "chrome"
	if got := a.browserAction(browserRequest{Action: "auto"}); got != "running" {
		t.Fatal("selection changed during live session")
	}
}
