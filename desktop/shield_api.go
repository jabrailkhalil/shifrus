package main

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

type shieldService struct {
	mu           sync.Mutex
	read         func() (shieldFile, error)
	apply        func(revision, mask string) error
	manualChange func() error
}

type shieldRequest struct {
	Action   string   `json:"action"`
	Revision string   `json:"revision,omitempty"`
	Selected []string `json:"selected,omitempty"`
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
		((req.Action == "save") != (len(req.Selected) > 0)) {
		writeJSON(w, 400, shieldView{Error: "invalid"})
		return
	}
	// Opening the hub and then its filter page can issue two status reads.
	// Serialize these rather than showing a spurious write conflict.
	if req.Action == "status" {
		s.mu.Lock()
		if r.Context().Err() != nil {
			s.mu.Unlock()
			return
		}
	} else if !s.mu.TryLock() {
		writeJSON(w, 409, shieldView{Error: "busy"})
		return
	}
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		writeJSON(w, 409, shieldView{Error: shieldError(err)})
		return
	}
	if req.Action == "status" {
		writeJSON(w, 200, f.view)
		return
	}
	if req.Revision != f.view.Revision {
		f.view.Error = "changed"
		writeJSON(w, 409, f.view)
		return
	}
	desired, err := f.render(req.Selected)
	if err != nil {
		writeJSON(w, 400, shieldView{Error: "invalid"})
		return
	}
	if shieldDigest(desired) == req.Revision {
		writeJSON(w, 200, f.view)
		return
	}
	mask, err := shieldMask(req.Selected)
	if err != nil {
		writeJSON(w, 400, shieldView{Error: "invalid"})
		return
	}
	if r.Context().Err() != nil {
		return
	}
	err = s.apply(req.Revision, mask)
	current, readErr := s.read()
	if readErr != nil {
		writeJSON(w, 409, shieldView{Error: shieldError(readErr)})
		return
	}
	if err == nil && shieldDigest(desired) != current.view.Revision {
		err = errVerification
	}
	if err != nil {
		current.view.Error = shieldError(err)
		writeJSON(w, 409, current.view)
		return
	}
	if s.manualChange != nil && s.manualChange() != nil {
		current.view.Error = "history"
		writeJSON(w, 409, current.view)
		return
	}
	writeJSON(w, 200, current.view)
}
