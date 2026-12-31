package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Paths, names and restrictive values come only from this list, never the UI.
// No blanket changes to policies, security products, networking or services.
type settingSpec struct {
	id, path, name         string
	limited                int
	policyPath, policyName string
}

var preferences = []settingSpec{
	{"ads", `Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo`, "Enabled", 0, `Software\Policies\Microsoft\Windows\AdvertisingInfo`, "DisabledByGroupPolicy"},
	{"offers", `Software\Microsoft\Windows\CurrentVersion\Privacy`, "TailoredExperiencesWithDiagnosticDataEnabled", 0, `Software\Policies\Microsoft\Windows\CloudContent`, "DisableTailoredExperiencesWithDiagnosticData"},
	{"language", `Control Panel\International\User Profile`, "HttpAcceptLanguageOptOut", 1, "", ""},
	{"usage", `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, "Start_TrackProgs", 0, `Software\Microsoft\Windows\CurrentVersion\Policies\Explorer`, "NoInstrumentation"},
}

const absentValue = -1

var errMismatch = errors.New("preference changed")

type preferenceStore interface {
	read(settingSpec) (int, error)
	replace(spec settingSpec, from, to int) error
	managed(settingSpec) (bool, error)
}

type changeHistory struct {
	Version     int             `json:"version"`
	Before      map[string]int  `json:"before"`
	Quick       map[string]bool `json:"quick,omitempty"`
	QuickFilter string          `json:"quickFilter,omitempty"`
	// No mode means a pre-switch installation. An absent/null selection uses
	// the defaults, while [] records an explicit choice to block no domains.
	Mode     string `json:"mode,omitempty"`
	AlwaysOn bool   `json:"alwaysOn,omitempty"`
	// An explicit subset never grows. Base is the digest of the non-Shifrus
	// bytes at activation, used to distinguish a reset from a replacement.
	FilterPinned  bool     `json:"filterPinned,omitempty"`
	FilterCatalog int      `json:"filterCatalog,omitempty"`
	FilterBase    string   `json:"filterBase,omitempty"`
	Selection     []string `json:"selection"`
	Excluded      []string `json:"excluded,omitempty"`
}

// Exclusions are opt-outs: an older history file includes every feature.
// Validate the whole allowlist and return a stable order for the revision.
func orderedExclusions(ids []string) ([]string, bool) {
	list := make([]string, 0, len(preferences)+2)
	for _, spec := range preferences {
		if slices.Contains(ids, spec.id) {
			list = append(list, spec.id)
		}
	}
	for _, id := range []string{"browser", "claude"} {
		if slices.Contains(ids, id) {
			list = append(list, id)
		}
	}
	return list, len(list) == len(ids) // Reject unknown IDs and duplicates.
}

func (h changeHistory) switchEnabled() bool {
	return h.Mode == "on" || (h.Mode == "" && (len(h.Quick) > 0 || h.QuickFilter != ""))
}

func (h changeHistory) browserProtection() bool {
	return h.switchEnabled() && !slices.Contains(h.Excluded, "browser")
}

func (h changeHistory) claudeProtection() bool {
	return h.switchEnabled() && !slices.Contains(h.Excluded, "claude")
}

const historyLimit = 20 << 10

type controls struct {
	mu          sync.Mutex
	store       preferenceStore
	historyFile string
}
type toggle struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Value  int    `json:"value"`
}
type changeRequest struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Expected *int   `json:"expected"`
}
type changeResult struct {
	Items []toggle `json:"items,omitempty"`
	Error string   `json:"error,omitempty"`
}

func specFor(id string) (settingSpec, bool) {
	for _, spec := range preferences {
		if id == spec.id {
			return spec, true
		}
	}
	return settingSpec{}, false
}

func (c *controls) load() (changeHistory, error) {
	h := changeHistory{Version: 1, Before: map[string]int{}, Excluded: []string{}}
	if c.historyFile == "" {
		return h, os.ErrInvalid
	}
	f, err := os.Open(c.historyFile)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, historyLimit+1))
	if err != nil || len(raw) > historyLimit {
		return h, os.ErrInvalid
	}
	var loaded changeHistory
	if json.Unmarshal(raw, &loaded) != nil || loaded.Version != 1 || loaded.Before == nil {
		return h, os.ErrInvalid
	}
	for id, v := range loaded.Before {
		s, ok := specFor(id)
		if !ok || v < absentValue || v > 1 || v == s.limited {
			return h, os.ErrInvalid
		}
	}
	for id, owned := range loaded.Quick {
		if _, ok := loaded.Before[id]; !owned || !ok {
			return h, os.ErrInvalid
		}
	}
	if loaded.QuickFilter != "" && len(loaded.QuickFilter) != 64 {
		return h, os.ErrInvalid
	}
	if loaded.FilterCatalog != 0 && (loaded.FilterCatalog < len(loaded.Selection) || loaded.FilterCatalog > historyLimit) ||
		loaded.FilterBase != "" && len(loaded.FilterBase) != 64 {
		return h, os.ErrInvalid
	}
	if loaded.Mode != "" && loaded.Mode != "on" && loaded.Mode != "off" {
		return h, os.ErrInvalid
	}
	ids, valid := orderedExclusions(loaded.Excluded)
	if !valid {
		return h, os.ErrInvalid
	}
	loaded.Excluded = ids
	seen := map[string]bool{}
	for _, host := range loaded.Selection {
		if !validEndpoint(host) || seen[host] {
			return h, os.ErrInvalid
		}
		seen[host] = true
	}
	return loaded, nil
}

func (c *controls) save(h changeHistory) error {
	data, err := json.Marshal(h)
	if err != nil || len(data) > historyLimit {
		return os.ErrInvalid
	}
	dir := filepath.Dir(c.historyFile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".privacy-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), c.historyFile)
}

func (c *controls) inspect(s settingSpec, h changeHistory) toggle {
	item := toggle{ID: s.id, Status: "unavailable", Value: absentValue}
	if locked, err := c.store.managed(s); err != nil {
		return item
	} else if locked {
		item.Status = "managed"
		return item
	}
	v, err := c.store.read(s)
	if err != nil || v < absentValue || v > 1 {
		return item
	}
	item.Value = v
	_, changed := h.Before[s.id]
	switch {
	case v == s.limited && changed:
		item.Status = "reversible"
	case v == s.limited:
		item.Status = "limited"
	case changed:
		item.Status = "external"
	case v == absentValue:
		item.Status = "default"
	default:
		item.Status = "available"
	}
	return item
}

func (c *controls) apply(req changeRequest, h changeHistory) string {
	return c.applySetting(req, h, false)
}

func (c *controls) applySetting(req changeRequest, h changeHistory, quick bool) string {
	spec, ok := specFor(req.ID)
	if !ok || req.Expected == nil {
		return "invalid"
	}
	entry := c.inspect(spec, h)
	if *req.Expected != entry.Value {
		return "changed"
	}
	switch req.Action {
	case "discard":
		// An external edit wins. Offer to forget the outdated undo record only.
		if entry.Status != "external" {
			return "changed"
		}
		delete(h.Before, spec.id)
		delete(h.Quick, spec.id)
		if c.save(h) != nil {
			return "history"
		}
		return ""
	case "limit":
		if entry.Status != "available" && entry.Status != "default" {
			return "changed"
		}
		h.Before[spec.id] = entry.Value
		if quick {
			if h.Quick == nil {
				h.Quick = make(map[string]bool)
			}
			h.Quick[spec.id] = true
		}
		// Write-ahead undo. Refuse to touch the preference if saving fails.
		if c.save(h) != nil {
			return "history"
		}
	case "restore":
		if entry.Status != "reversible" {
			return "changed"
		}
	default:
		return "invalid"
	}
	target := spec.limited
	if req.Action == "restore" {
		target = h.Before[spec.id]
	}
	// A failed write must never claim a change another program made.
	failed := func(reason string) string {
		if req.Action == "limit" {
			delete(h.Before, spec.id)
			delete(h.Quick, spec.id)
			if c.save(h) != nil {
				return "history"
			}
		}
		return reason
	}
	if locked, err := c.store.managed(spec); err != nil || locked {
		return failed("changed")
	}
	if err := c.store.replace(spec, entry.Value, target); err != nil {
		if errors.Is(err, errMismatch) {
			return failed("changed")
		}
		return failed("write")
	}
	v, err := c.store.read(spec)
	if err != nil || v != target {
		return "verify"
	}
	if req.Action == "restore" {
		delete(h.Before, spec.id)
		delete(h.Quick, spec.id)
		if c.save(h) != nil {
			return "history"
		}
	}
	return ""
}

func (c *controls) run(req changeRequest) changeResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	var result changeResult
	h, err := c.load()
	if err != nil {
		return changeResult{Error: "history"}
	}
	if req.Action != "read" {
		result.Error = c.apply(req, h)
		h, err = c.load()
		if err != nil {
			return changeResult{Error: "history"}
		}
	}
	for _, s := range preferences {
		result.Items = append(result.Items, c.inspect(s, h))
	}
	return result
}

func (c *controls) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Only the app's local UI may submit a change. Host and token checked by middleware.
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req changeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.Action == "" {
		writeJSON(w, http.StatusBadRequest, changeResult{Error: "invalid"})
		return
	}
	result := c.run(req)
	code := http.StatusOK
	if result.Error == "invalid" {
		code = http.StatusBadRequest
	} else if result.Error != "" {
		code = http.StatusConflict
	}
	writeJSON(w, code, result)
}
