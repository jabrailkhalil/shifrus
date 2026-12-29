package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
)

// Basic protection shares the same locks, policy checks and undo file as the
// individual settings. Lock order is always filter first, then preferences.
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
	Filter   string   `json:"filter,omitempty"`
	Domains  int      `json:"domains"`
	Items    []toggle `json:"items,omitempty"`
	CanApply bool     `json:"canApply"`
	CanUndo  bool     `json:"canUndo"`
	Error    string   `json:"error,omitempty"`
}

func (c *controls) detachQuickFilter() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, err := c.load()
	if err != nil || h.QuickFilter == "" {
		return err
	}
	h.QuickFilter = ""
	return c.save(h)
}

func selectedDigest(names []string) string {
	keys := append([]string(nil), names...)
	sort.Strings(keys)
	return shieldDigest([]byte(strings.Join(keys, "\n")))
}

// Never widen an existing filter. Unchecked domains can be user exceptions.
// An unrelated hosts edit does not prevent undo of our unchanged block.
func basicFilter(f shieldFile, err error, h changeHistory) (string, []string) {
	if err != nil {
		return "unavailable", nil
	}
	if names := f.view.Active; len(names) > 0 {
		if h.QuickFilter == selectedDigest(names) {
			return "reversible", names
		}
		return "limited", names
	}
	excluded := map[string]bool{}
	for _, host := range f.view.Existing {
		excluded[host] = true
	}
	var names []string
	for _, r := range f.view.Rules {
		if !excluded[r.Host] {
			names = append(names, r.Host)
		}
	}
	if len(names) == 0 {
		return "unavailable", nil
	}
	return "available", names
}

func (b *basicProtection) inspect(h changeHistory, f shieldFile, err error) (basicView, []string) {
	kind, names := basicFilter(f, err, h)
	v := basicView{Filter: kind, Domains: len(names), CanUndo: kind == "reversible", CanApply: kind == "available"}
	for _, spec := range preferences {
		item := b.controls.inspect(spec, h)
		if item.Status == "reversible" && !h.Quick[item.ID] {
			item.Status = "limited"
		}
		v.CanUndo = v.CanUndo || item.Status == "reversible"
		v.CanApply = v.CanApply || item.Status == "available" || item.Status == "default"
		v.Items = append(v.Items, item)
	}
	// Reject stale clicks even if the number of enabled rules stayed the same.
	snapshot, _ := json.Marshal(v)
	v.Revision = shieldDigest(append(snapshot, f.view.Revision...))
	return v, names
}

func (b *basicProtection) changeFilter(h changeHistory, f shieldFile, names []string, undo bool) string {
	if undo {
		names = nil
	}
	mask, err := shieldMask(names)
	if err != nil {
		return "invalid"
	}
	expected, err := f.render(names)
	if err != nil {
		return shieldError(err)
	}
	before := h.QuickFilter
	if !undo {
		h.QuickFilter = selectedDigest(names)
		if b.controls.save(h) != nil {
			return "history"
		}
	}
	err = b.shield.apply(f.view.Revision, mask)
	current, readErr := b.shield.read()
	if readErr != nil {
		return shieldError(readErr)
	}
	if current.view.Revision != shieldDigest(expected) {
		// A declined UAC prompt must not create ownership of a future manual filter.
		if !undo && selectedDigest(current.view.Active) != h.QuickFilter {
			h.QuickFilter = before
			if b.controls.save(h) != nil {
				return "history"
			}
		}
		if err != nil {
			return shieldError(err)
		}
		return "verify"
	}
	if undo {
		h.QuickFilter = ""
		if b.controls.save(h) != nil {
			return "history"
		}
	}
	return shieldError(err)
}

func (b *basicProtection) run(ctx context.Context, req basicRequest) basicView {
	if req.Action == "status" {
		b.shield.mu.Lock()
	} else if !b.shield.mu.TryLock() {
		return basicView{Error: "busy"}
	}
	defer b.shield.mu.Unlock()
	c := b.controls
	c.mu.Lock()
	defer c.mu.Unlock()
	read := func() (basicView, changeHistory, shieldFile, []string) {
		h, err := c.load()
		if err != nil {
			return basicView{Error: "history"}, h, shieldFile{}, nil
		}
		f, err := b.shield.read()
		v, names := b.inspect(h, f, err)
		return v, h, f, names
	}
	v, h, f, names := read()
	if v.Error != "" || req.Action == "status" {
		return v
	}
	if req.Revision != v.Revision || ctx.Err() != nil {
		v.Error = "changed"
		return v
	}
	undo := req.Action == "undo"
	if !undo && req.Action != "apply" {
		v.Error = "invalid"
		return v
	}
	// The optional administrator prompt is first. A refusal leaves the current
	// user's preferences untouched. Never retry elevation automatically.
	if (undo && v.Filter == "reversible") || (!undo && v.Filter == "available") {
		if reason := b.changeFilter(h, f, names, undo); reason != "" {
			current, _, _, _ := read()
			current.Error = reason
			return current
		}
	}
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
		h, err := c.load()
		if err != nil {
			reason = "history"
			break
		}
		if undo && !h.Quick[entry.ID] {
			reason = "changed"
			continue
		}
		result := c.applySetting(changeRequest{Action: action, ID: entry.ID, Expected: &entry.Value}, h, true)
		if result != "" {
			reason = result
		}
		if reason == "history" {
			break
		}
	}
	current, _, _, _ := read()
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
		!(req.Action == "status" && req.Revision == "" || (req.Action == "apply" || req.Action == "undo") && len(req.Revision) == 64) {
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
