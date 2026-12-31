package main

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

type shieldService struct {
	mu       sync.Mutex
	read     func() (shieldFile, error)
	apply    func(revision, mask string) error
	controls *controls
}

type shieldRequest struct {
	Action   string   `json:"action"`
	Revision string   `json:"revision,omitempty"`
	Selected []string `json:"selected"`
}

type shieldSettings struct {
	shieldView
	Selected      []string `json:"selected"`
	Enabled       bool     `json:"enabled"`
	AlwaysOn      bool     `json:"alwaysOn"`
	BasicRevision string   `json:"basicRevision"`
}

func shieldError(err error) string {
	switch err {
	case nil:
		return ""
	case errConflict, errModified, errFormat, errChoice, errElevation, errVerification:
		return err.Error()
	default:
		return "denied"
	}
}

func (s protectionState) settings() shieldSettings {
	result := shieldSettings{
		shieldView: s.file.view, Selected: s.selected,
		Enabled: s.view.Enabled, AlwaysOn: s.view.AlwaysOn, BasicRevision: s.view.Revision,
	}
	// Also invalidate edits if the mode or saved selection changes while
	// hosts is unchanged. The elevated helper still uses the real file digest.
	result.Revision = s.view.Revision
	result.Error = s.view.Error
	if result.Error == "" {
		result.Error = shieldError(s.readErr)
	}
	return result
}

func (s *shieldService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	var req shieldRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF ||
		(req.Action != "status" && req.Action != "save" && req.Action != "disable") ||
		(req.Action == "status" && req.Revision != "") ||
		((req.Action == "save") != (req.Selected != nil)) {
		writeJSON(w, 400, shieldView{Error: "invalid"})
		return
	}
	if req.Action == "status" {
		s.mu.Lock()
	} else if !s.mu.TryLock() {
		writeJSON(w, 409, shieldView{Error: "busy"})
		return
	}
	defer s.mu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	b := basicProtection{s.controls, s}
	b.controls.mu.Lock()
	defer b.controls.mu.Unlock()
	before := b.inspect()
	view := before.settings()
	if view.Error != "" {
		writeJSON(w, 409, view)
		return
	}
	if req.Action == "status" {
		writeJSON(w, 200, view)
		return
	}
	if req.Revision != view.Revision {
		view.Error = "changed"
		writeJSON(w, 409, view)
		return
	}
	if _, err := before.file.render(req.Selected); err != nil {
		writeJSON(w, 400, shieldView{Error: "invalid"})
		return
	}
	next := before.history
	next.Selection = req.Selected
	next.FilterCatalog = len(shieldRules)
	next.FilterPinned = selectedDigest(req.Selected) != selectedDigest(availableSelection(before.file, nil))
	if len(req.Selected) == 0 {
		next.Selection = []string{}
		next.AlwaysOn = false
	}
	// With the main switch off, editing a linked filter only updates the
	// saved selection. No hosts write or elevation is required.
	reason := b.saveFilter(r.Context(), before, next, true)
	result := b.inspect().settings()
	if result.Error == "" {
		result.Error = reason
	}
	status := 200
	if result.Error != "" {
		status = 409
	}
	writeJSON(w, status, result)
}
