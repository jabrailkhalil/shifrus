package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
)

// Basic protection and the detailed filter editor share one mode and one
// undo file. Lock order is always filter first, then preferences.
type basicProtection struct {
	controls *controls
	shield   *shieldService
}

type basicRequest struct {
	Action   string `json:"action"`
	Revision string `json:"revision,omitempty"`
}

type basicView struct {
	Revision string   `json:"revision,omitempty"`
	Enabled  bool     `json:"enabled"`
	AlwaysOn bool     `json:"alwaysOn"`
	Partial  bool     `json:"partial"`
	Filter   string   `json:"filter,omitempty"`
	Domains  int      `json:"domains"`
	Items    []toggle `json:"items,omitempty"`
	CanApply bool     `json:"canApply"`
	CanUndo  bool     `json:"canUndo"`
	Error    string   `json:"error,omitempty"`
}

type protectionState struct {
	view     basicView
	history  changeHistory
	file     shieldFile
	readErr  error
	selected []string
}

func selectedDigest(names []string) string {
	keys := append([]string(nil), names...)
	sort.Strings(keys)
	return shieldDigest([]byte(strings.Join(keys, "\n")))
}

// Resolve saved names against this release's catalogue, not the positions
// of an earlier release's rules. Entries outside our hosts block always win.
func availableSelection(f shieldFile, selection []string) []string {
	chosen, excluded := map[string]bool{}, map[string]bool{}
	for _, h := range selection {
		chosen[h] = true
	}
	for _, h := range f.view.Existing {
		excluded[h] = true
	}
	names := make([]string, 0, len(f.view.Rules))
	for _, r := range f.view.Rules {
		if !excluded[r.Host] && (selection == nil || chosen[r.Host]) {
			names = append(names, r.Host)
		}
	}
	return names
}

func (s *protectionState) inspectFilter() {
	h, v := &s.history, &s.view
	active := s.file.view.Active
	// Read-only migration. A complete unmodified legacy block follows the
	// switch. A manually narrowed filter stays independent until explicitly
	// linked. An edited block or a different user's later change is not ours.
	if h.Mode == "" && s.readErr == nil {
		h.Mode = "off"
		if len(h.Quick) > 0 || h.QuickFilter != "" {
			h.Mode = "on"
		}
		if len(active) > 0 && h.QuickFilter == "" {
			if _, err := shieldMask(active); err == nil {
				h.QuickFilter = selectedDigest(active)
				if h.QuickFilter == selectedDigest(availableSelection(s.file, nil)) {
					h.Mode = "on"
				} else {
					h.AlwaysOn = true
				}
			}
		}
	}
	v.Enabled = h.Mode == "on" || (h.Mode == "" && (len(h.Quick) > 0 || h.QuickFilter != ""))
	v.AlwaysOn = h.AlwaysOn
	s.selected = availableSelection(s.file, h.Selection)
	switch {
	case s.readErr != nil:
		s.selected = h.Selection
		v.Filter = "unavailable"
		v.Partial = true
	case len(active) > 0:
		s.selected = availableSelection(s.file, active)
		v.Filter = "limited"
		if h.QuickFilter == selectedDigest(active) {
			if !v.AlwaysOn {
				v.Filter = "reversible"
			}
			// Remember the exact list before disabling it, never expand exceptions.
			if h.Selection == nil {
				h.Selection = active
			}
		} else {
			v.Partial = true
		}
	case h.Selection != nil && len(h.Selection) == 0:
		v.Filter = "empty"
	case len(s.selected) == 0:
		v.Filter = "unavailable"
	default:
		v.Filter = "available"
	}
	v.Domains = len(s.selected)
}

func (b *basicProtection) inspect() protectionState {
	var s protectionState
	h, err := b.controls.load()
	if err != nil {
		s.view.Error = "history"
		return s
	}
	s.history = h
	s.file, s.readErr = b.shield.read()
	s.inspectFilter()
	v := &s.view
	v.CanApply = v.Filter == "available"
	for _, spec := range preferences {
		item := b.controls.inspect(spec, h)
		if item.Status == "reversible" && !h.Quick[item.ID] {
			item.Status = "limited"
		}
		// An interrupted undo may already have removed the hosts block.
		if item.Status == "reversible" && !v.Enabled {
			v.Enabled = true
			v.Partial = true
		}
		v.CanApply = v.CanApply || item.Status == "available" || item.Status == "default"
		v.Items = append(v.Items, item)
	}
	v.CanUndo = v.Enabled
	v.CanApply = v.CanApply || !v.Enabled
	if v.Enabled {
		for _, item := range v.Items {
			if item.Status != "limited" && item.Status != "reversible" {
				v.Partial = true
			}
		}
	}
	if (v.Enabled || v.AlwaysOn) && (v.Filter == "unavailable" || v.Filter == "available") {
		v.Partial = true
	}
	// A different choice of equal size in the inactive editor also expires
	// pending clicks. Keep the actual names and registry backup out of the UI.
	snapshot, _ := json.Marshal(v)
	v.Revision = shieldDigest(append(snapshot, s.file.view.Revision+selectedDigest(s.selected)...))
	return s
}

// Apply a single verified change to hosts before touching Windows settings.
// On refusal, restore the previous choice so an unrelated future block can
// never be mistaken for our own. A status read never writes anything.
func (b *basicProtection) saveFilter(ctx context.Context, s protectionState, next changeHistory, editor bool) string {
	if ctx.Err() != nil {
		return "changed"
	}
	if s.readErr != nil {
		return shieldError(s.readErr)
	}
	active := s.file.view.Active
	// Turning off the main switch must never re-enable or rewrite an
	// independent filter, including one removed elsewhere in the meantime.
	if !editor && next.Mode == "off" && next.AlwaysOn && s.history.AlwaysOn {
		if b.controls.save(next) != nil {
			return "history"
		}
		return ""
	}
	if len(active) > 0 && s.history.QuickFilter != selectedDigest(active) {
		// A different instance edited the block. Only the explicit rule editor
		// used in an active mode can replace it. An edit saved while off
		// must never silently remove the other user's active filter.
		if next.AlwaysOn != s.history.AlwaysOn || editor && next.Mode == "off" && !next.AlwaysOn {
			return "changed"
		}
		if !editor {
			if b.controls.save(next) != nil {
				return "history"
			}
			return ""
		}
	}
	var wanted []string
	if next.Mode == "on" || next.AlwaysOn {
		wanted = availableSelection(s.file, next.Selection)
		if next.AlwaysOn && !s.history.AlwaysOn && len(wanted) == 0 {
			return "invalid"
		}
	}
	next.QuickFilter = ""
	if len(wanted) > 0 {
		next.QuickFilter = selectedDigest(wanted)
		if next.Selection == nil {
			next.Selection = wanted
		}
	}
	if selectedDigest(wanted) == selectedDigest(active) {
		if b.controls.save(next) != nil {
			return "history"
		}
		return ""
	}
	mask, err := shieldMask(wanted)
	if err != nil {
		return shieldError(err)
	}
	expected, err := s.file.render(wanted)
	if err != nil {
		return shieldError(err)
	}

	// Save ownership before enabling. Before removing a filter, persist the
	// previous selection first, including exceptions migrated from 1.4.1.
	staged := next
	if len(wanted) == 0 {
		staged = s.history
	}
	if b.controls.save(staged) != nil {
		return "history"
	}
	err = b.shield.apply(s.file.view.Revision, mask)
	current, readErr := b.shield.read()
	if err != nil || readErr != nil || current.view.Revision != shieldDigest(expected) {
		if (readErr == nil || err != nil) && b.controls.save(s.history) != nil {
			return "history"
		}
		if err != nil {
			return shieldError(err)
		}
		if readErr != nil {
			return shieldError(readErr)
		}
		return "verify"
	}
	if len(wanted) == 0 && b.controls.save(next) != nil {
		return "history"
	}
	return ""
}

func (b *basicProtection) changeOptions(v basicView, undo bool) string {
	var reason string
	for _, entry := range v.Items {
		action := "limit"
		if undo {
			if entry.Status != "reversible" {
				continue
			}
			action = "restore"
		} else if entry.Status != "available" && entry.Status != "default" {
			continue
		}
		h, err := b.controls.load()
		if err != nil {
			return "history"
		}
		if undo && !h.Quick[entry.ID] {
			reason = "changed"
			continue
		}
		result := b.controls.applySetting(changeRequest{Action: action, ID: entry.ID, Expected: &entry.Value}, h, true)
		if result == "history" {
			return result
		}
		if result != "" {
			reason = result
		}
	}
	return reason
}

func (b *basicProtection) run(ctx context.Context, req basicRequest) basicView {
	if req.Action == "status" {
		b.shield.mu.Lock()
	} else if !b.shield.mu.TryLock() {
		return basicView{Error: "busy"}
	}
	defer b.shield.mu.Unlock()
	b.controls.mu.Lock()
	defer b.controls.mu.Unlock()
	s := b.inspect()
	v := s.view
	if v.Error != "" || req.Action == "status" {
		return v
	}
	if req.Revision != v.Revision || ctx.Err() != nil {
		v.Error = "changed"
		return v
	}
	next := s.history
	switch req.Action {
	case "apply":
		next.Mode = "on"
	case "undo":
		next.Mode = "off"
	case "always", "linked":
		next.AlwaysOn = req.Action == "always"
	default:
		v.Error = "invalid"
		return v
	}
	changing := req.Action == "apply" || req.Action == "undo"
	var reason string
	if s.readErr != nil && changing {
		// An unreadable or edited hosts file must not trap the user's Windows
		// preferences. Never touch the file, discard ownership, or claim the
		// switch is off while its block may still be present. Leave migration
		// for a successful read. This is separate from rejecting a UAC prompt.
		if req.Action == "undo" && !next.AlwaysOn && next.QuickFilter != "" {
			next.Mode = "on"
		}
		if s.history.Mode != "" && b.controls.save(next) != nil {
			reason = "history"
		}
	} else {
		reason = b.saveFilter(ctx, s, next, false)
	}
	if reason == "" && changing {
		reason = b.changeOptions(v, req.Action == "undo")
		if reason == "" {
			reason = shieldError(s.readErr)
		}
	}
	current := b.inspect().view
	if current.Error == "" {
		current.Error = reason
	}
	return current
}

func (b *basicProtection) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	var req basicRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF ||
		!(req.Action == "status" && req.Revision == "" || (req.Action == "apply" || req.Action == "undo" || req.Action == "always" || req.Action == "linked") && len(req.Revision) == 64) {
		writeJSON(w, 400, basicView{Error: "invalid"})
		return
	}
	v := b.run(r.Context(), req)
	code := 200
	if v.Error != "" {
		code = 409
	}
	writeJSON(w, code, v)
}
