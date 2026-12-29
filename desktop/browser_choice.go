package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"shifrus/internal/browser"
)

// Browser preferences are local to the app. A new random UI port on every
// launch means that window.localStorage cannot retain this choice reliably.
type browserChoice struct {
	// Pre-1.4.2 files only have an ID. Keep it as a fallback in Auto until the
	// user explicitly picks a browser from the new list.
	Pinned     bool   `json:"pinned,omitempty"`
	ShieldOnly bool   `json:"shieldOnly,omitempty"`
	ID         string `json:"id"`
	ManualPath string `json:"manualPath,omitempty"`
}

func readChoice(path string) browserChoice {
	var saved browserChoice
	f, err := os.Open(path)
	if err != nil {
		return saved
	}
	defer f.Close()
	if json.NewDecoder(io.LimitReader(f, 256<<10)).Decode(&saved) != nil {
		return browserChoice{}
	}
	return saved
}

func (c browserChoice) save(path string) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".browser-choice-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Ordinary detected installations always keep their original profile IDs.
// The UI receives only the ID and the label, never a command or a file path.
func browserChoices(detected []browser.Browser, saved browserChoice) ([]browser.Browser, string) {
	selected := saved.ID
	if saved.ManualPath != "" {
		if item, err := browser.Manual(saved.ManualPath); err == nil {
			duplicate := false
			for _, other := range detected {
				if browser.SameFile(item, other) {
					duplicate = true
					if selected == item.ID {
						selected = other.ID
					}
					break
				}
			}
			if !duplicate {
				detected = append(detected, item)
			}
		}
	}
	if selected == "" && len(detected) == 1 {
		selected = detected[0].ID
	}
	return detected, selected
}

func (a *appState) initBrowsers(path string, allowPicker bool) {
	a.choiceFile = path
	a.choice = readChoice(path)
	a.canPick = allowPicker && browser.HasPicker
	a.rescanLocked()
}

func catalogContains(entries []browser.Browser, id string) bool {
	for _, b := range entries {
		if b.ID == id {
			return true
		}
	}
	return false
}

func automaticBrowser(entries []browser.Browser, active []string, system, saved string) string {
	for _, id := range active {
		if catalogContains(entries, id) {
			return id
		}
	}
	if catalogContains(entries, system) {
		return system
	}
	if catalogContains(entries, saved) {
		return saved
	}
	if len(entries) > 0 {
		return entries[0].ID
	}
	return ""
}

// The two-second state poll never scans windows or re-evaluates the choice.
func (a *appState) scanBrowsers(choice browserChoice) ([]browser.Browser, string, []string) {
	entries, selected := browserChoices(browser.Detect(), choice)
	a.mu.RLock()
	panel, canPick := a.uiCmd, a.canPick
	a.mu.RUnlock()
	if !canPick {
		return entries, selected, nil
	}
	var pid int
	if panel != nil && panel.Process != nil {
		pid = panel.Process.Pid
	}
	active := browser.WindowBrowsers(entries, pid)
	if !choice.Pinned {
		var system string
		if len(active) == 0 && len(entries) > 1 {
			system = browser.DefaultBrowser(entries)
		}
		selected = automaticBrowser(entries, active, system, selected)
	}
	return entries, selected, active
}

func (a *appState) rescanLocked() {
	a.mu.RLock()
	choice := a.choice
	previous, canPick := a.selectedBrowserID, a.canPick
	a.mu.RUnlock()
	if previous != "" && choice.ID == "" && !canPick {
		choice.ID = previous
	}
	entries, selected, active := a.scanBrowsers(choice)
	a.mu.Lock()
	a.browsers, a.selectedBrowserID, a.activeBrowsers = entries, selected, active
	a.mu.Unlock()
}

type browserRequest struct {
	Action    string `json:"action,omitempty"`
	BrowserID string `json:"browserId,omitempty"`
	Language  string `json:"language,omitempty"`
}

func readBrowserRequest(w http.ResponseWriter, r *http.Request) (browserRequest, error) {
	var request browserRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&request); err != nil {
		return request, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return request, errors.New("invalid request")
	}
	return request, nil
}

// All catalog mutations and Start/Stop use opMu. Never hold the snapshot
// mutex across native dialogs or discovery. No endpoint accepts a path.
func (a *appState) browserAction(req browserRequest) string {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.mu.RLock()
	running := a.runningBrowserID
	choice := a.choice
	panel := a.uiCmd
	canPick := a.canPick
	a.mu.RUnlock()
	if running != "" {
		if req.Action == "active" && req.BrowserID == "" {
			// A running profile owns the selection until the user stops it.
			return ""
		}
		return "running"
	}
	switch req.Action {
	case "shieldOnly", "withShield":
		if !canPick || req.BrowserID != "" {
			return "invalid"
		}
		choice.ShieldOnly = req.Action == "shieldOnly"
	case "auto", "active":
		if !canPick || req.BrowserID != "" {
			return "invalid"
		}
		if req.Action == "active" {
			a.rescanLocked()
			return ""
		}
		choice.Pinned = false
	case "refresh":
		a.rescanLocked()
		return ""
	case "select":
		b, ok := a.findBrowser(req.BrowserID)
		if !ok || !browser.Available(b) {
			a.rescanLocked()
			return "missing"
		}
		choice.ID = b.ID
		choice.Pinned = true
	case "browse":
		if !canPick {
			return "unsupported"
		}
		path, err := browser.Pick(panelWindow(panel), req.Language == "ru")
		if err != nil {
			return "picker"
		}
		if path == "" {
			return "cancelled"
		}
		item, err := browser.Manual(path)
		if err != nil {
			return "unsupported"
		}
		choice.ID = item.ID
		choice.Pinned = true
		for _, known := range browser.Detect() {
			if browser.SameFile(item, known) {
				choice.ID = known.ID
				break
			}
		}
		if choice.ID == item.ID {
			choice.ManualPath = item.Path
		}
	case "forget":
		if choice.ManualPath == "" {
			return "invalid"
		}
		if strings.HasPrefix(choice.ID, "manual-") {
			choice.ID = ""
			choice.Pinned = false
		}
		choice.ManualPath = ""
	default:
		return "invalid"
	}
	entries, selected, active := a.scanBrowsers(choice)
	if (req.Action == "select" || req.Action == "browse") && !catalogContains(entries, selected) {
		a.rescanLocked()
		return "missing"
	}
	// A read-only profile still allows using the selection for this session.
	err := choice.save(a.choiceFile)
	a.mu.Lock()
	a.browsers, a.choice, a.selectedBrowserID = entries, choice, selected
	a.activeBrowsers = active
	a.choiceTemporary = err != nil
	a.lastError = ""
	a.mu.Unlock()
	return ""
}

func (a *appState) serveBrowserChoice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	req, err := readBrowserRequest(w, r)
	code := "invalid"
	if err == nil {
		code = a.browserAction(req)
	}
	status := http.StatusOK
	if code != "" && code != "cancelled" {
		status = http.StatusBadRequest
	}
	writeJSON(w, status, struct {
		stateResponse
		Code string `json:"choiceResult,omitempty"`
	}{a.snapshot(), code})
}
