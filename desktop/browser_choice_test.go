package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shifrus/internal/browser"
)

func TestBrowserChoiceNoSilentSwitch(t *testing.T) {
	chrome, edge := browser.Browser{ID: "chrome"}, browser.Browser{ID: "edge"}
	for _, tc := range []struct {
		list        []browser.Browser
		saved, want string
	}{
		{nil, "", ""},
		{[]browser.Browser{chrome}, "", "chrome"},
		{[]browser.Browser{chrome, edge}, "", ""},
		{[]browser.Browser{edge, chrome}, "chrome", "chrome"},
		{[]browser.Browser{edge}, "chrome", "chrome"},
		{nil, "manual-gone", "manual-gone"},
	} {
		got, selected := browserChoices(tc.list, browserChoice{ID: tc.saved})
		if len(got) != len(tc.list) || selected != tc.want {
			t.Errorf("list %v saved %q -> %q", tc.list, tc.saved, selected)
		}
	}
}

func TestBrowserChoiceFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "данные программы", "browser-choice.json")
	if got := readChoice(file); got != (browserChoice{}) {
		t.Fatal(got)
	}
	for _, value := range []browserChoice{
		{ID: "edge"}, {ID: "manual-abc", ManualPath: filepath.Join(dir, "Новая папка", "chrome.exe")}, {ID: "chrome"},
	} {
		if err := value.save(file); err != nil {
			t.Fatal(err)
		}
		if got := readChoice(file); got != value {
			t.Fatalf("saved %+v, read %+v", value, got)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil || len(entries) != 1 {
		t.Fatal("temporary file left behind", err)
	}
	if err := os.WriteFile(file, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readChoice(file); got != (browserChoice{}) {
		t.Fatal("invalid choice file accepted")
	}
	if err := (browserChoice{}).save(filepath.Join(file, "bad")); err == nil {
		t.Fatal("expected write error")
	}
}

func TestBrowserAPIRejectsInjectedPathsAndInvalidRequests(t *testing.T) {
	a := appState{choice: browserChoice{ManualPath: "private-folder"}, browsers: []browser.Browser{{ID: "chrome", Path: "private-folder/chrome.exe"}}}
	for _, body := range []string{"", "{}", "null", "[]", "{", "{} {}", "{\"action\":\"browse\",\"path\":\"xxx\"}", "{\"action\":\"browse\"}", "{\"action\":\"unknown\"}", "{\"action\":\"forget\",\"language\":\"" + strings.Repeat("x", 4500) + "\"}"} {
		w := httptest.NewRecorder()
		a.serveBrowserChoice(w, httptest.NewRequest(http.MethodPost, "/api/browsers", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "private-folder") {
			t.Fatalf("unexpected result status=%d body=%s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	a.serveBrowserChoice(w, httptest.NewRequest(http.MethodGet, "/api/browsers", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatal(w.Code)
	}
}

func TestChoiceLockedWhileRunning(t *testing.T) {
	a := appState{browsers: []browser.Browser{{ID: "chrome"}, {ID: "edge"}}, selectedBrowserID: "chrome", runningBrowserID: "chrome", canPick: true}
	for _, action := range []string{"select", "browse", "refresh", "forget"} {
		if got := a.browserAction(browserRequest{Action: action, BrowserID: "edge"}); got != "running" {
			t.Fatal(action, got)
		}
	}
	for _, id := range []string{"", "edge", "not-in-list"} {
		if err := a.launch(context.Background(), id); err == nil {
			t.Fatalf("launch %q should fail", id)
		}
	}
	s := a.snapshot()
	if s.RunningBrowserID != "chrome" || s.SelectedBrowserID != "chrome" {
		t.Fatal("changed the active profile")
	}
}

func TestLaunchDoesNotFallback(t *testing.T) {
	a := appState{browsers: []browser.Browser{{ID: "gone", Path: filepath.Join(t.TempDir(), "missing.exe")}}, selectedBrowserID: "gone"}
	for _, id := range []string{"", "unknown", "gone"} {
		if a.launch(context.Background(), id) == nil {
			t.Fatal("unexpected launch", id)
		}
	}
	if s := a.snapshot(); s.RunningBrowserID != "" || s.SelectedBrowserID != "gone" {
		t.Fatal(s)
	}
}

func TestSessionOnlyChoice(t *testing.T) {
	list := browser.Detect()
	if len(list) == 0 {
		t.Skip("no local browser")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a := appState{browsers: list, choiceFile: filepath.Join(file, "cannot-create")}
	if code := a.browserAction(browserRequest{Action: "select", BrowserID: list[0].ID}); code != "" {
		t.Fatal(code)
	}
	if s := a.snapshot(); !s.ChoiceTemporary || s.SelectedBrowserID != list[0].ID {
		t.Fatal(s)
	}
}

func TestLegacyShieldChoiceCannotTriggerPrivateLaunch(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "choice.json")
	if err := os.WriteFile(cfg, []byte(`{"id":"firefox","pinned":true,"shieldOnly":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	saved := readChoice(cfg)
	if saved.ID != "firefox" || !saved.Pinned {
		t.Fatal(saved)
	}
	a := appState{canPick: true, choiceFile: cfg}
	for _, action := range []string{"withShield", "shieldOnly"} {
		if a.browserAction(browserRequest{Action: action}) != "invalid" {
			t.Fatal("obsolete action accepted", action)
		}
	}
}
