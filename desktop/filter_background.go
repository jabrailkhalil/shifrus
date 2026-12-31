package main

import (
	"context"
	"time"
)

// The original filter shipped with 139 hosts. The next ten were already
// selectable before this migration was introduced. A 139-entry history
// cannot tell us whether somebody later unchecked those ten; keep them out.
// Never infer "all" from the size alone, or grow an explicit custom preset.
func automaticCatalog(h changeHistory) int {
	if h.FilterPinned || len(h.Selection) == 0 {
		return 0
	}
	if h.FilterCatalog != 0 {
		return h.FilterCatalog
	}
	const first, previous = 139, 149
	if len(h.Selection) != first && len(h.Selection) != previous {
		return 0
	}
	prefix := make([]string, len(h.Selection))
	for i, r := range shieldRules[:len(prefix)] {
		prefix[i] = r.Host
	}
	if selectedDigest(prefix) != selectedDigest(h.Selection) {
		return 0
	}
	return previous
}

func updatedSelection(f shieldFile, h changeHistory) []string {
	start := automaticCatalog(h)
	if start == 0 || start >= len(shieldRules) {
		return h.Selection
	}
	names := append([]string(nil), h.Selection...)
	for _, r := range shieldRules[start:] {
		names = append(names, r.Host)
	}
	return availableSelection(f, names)
}

// Only a committed activation from this user can be maintained. Do not
// claim legacy blocks based on status, or undo a new hosts alias. A missing
// block is repairable only on the exact base recorded at activation.
func (s protectionState) filterSync() []string {
	h := s.history
	if s.readErr != nil || (!h.AlwaysOn && h.Mode != "on") || len(h.Selection) == 0 ||
		h.QuickFilter == "" || h.QuickFilter != selectedDigest(h.Selection) {
		return nil
	}
	active := s.file.view.Active
	if len(active) == 0 {
		if h.FilterBase != shieldDigest(s.file.user) {
			return nil
		}
	} else if h.QuickFilter != selectedDigest(active) {
		return nil
	}
	if len(availableSelection(s.file, h.Selection)) != len(h.Selection) {
		return nil
	}
	wanted := updatedSelection(s.file, h)
	if len(wanted) <= len(active) {
		return nil
	}
	return wanted
}

// The editor path also handles a filter explicitly kept on while the
// main switch is off. Only call after filterSync verified its ownership.
func (b *basicProtection) syncFilter(ctx context.Context, s protectionState, names []string, write filterWriter) string {
	next := s.history
	next.Selection = names
	if automaticCatalog(s.history) > 0 {
		next.FilterCatalog = len(shieldRules)
	}
	return b.saveFilterWith(ctx, s, next, true, write)
}

// Windows enforces the rules even while the panel is unloaded. This worker
// only maintains our block; it never opens a socket, elevates, launches a
// browser, touches another preference, or stores traffic or process names.
type filterKeeper struct {
	gate        *exitGate
	basic       *basicProtection
	write       filterWriter
	lastFailure string
}

func (k *filterKeeper) check(ctx context.Context) string {
	if !k.gate.mu.TryRLock() {
		return "busy"
	}
	defer k.gate.mu.RUnlock()
	if k.gate.closed || ctx.Err() != nil {
		return "closed"
	}
	b := k.basic
	if !b.shield.mu.TryLock() {
		return "busy"
	}
	defer b.shield.mu.Unlock()
	if !b.controls.mu.TryLock() {
		return "busy"
	}
	defer b.controls.mu.Unlock()
	h, err := b.controls.load()
	if err != nil {
		return "history"
	}
	if h.QuickFilter == "" || h.Mode != "on" && !h.AlwaysOn {
		k.lastFailure = ""
		return ""
	}
	file, err := b.shield.read()
	if err != nil {
		return shieldError(err)
	}
	s := protectionState{history: h, file: file}
	wanted := s.filterSync()
	if len(wanted) == 0 {
		k.lastFailure = ""
		return ""
	}
	// On a normal unelevated desktop this may require the user to approve.
	// Don't keep touching the undo file on every tick while access is denied.
	key := file.view.Revision + h.QuickFilter + selectedDigest(wanted)
	if key == k.lastFailure {
		return "pending"
	}
	reason := b.syncFilter(ctx, s, wanted, k.write)
	if reason == "denied" || reason == "elevation" {
		k.lastFailure = key
	} else {
		k.lastFailure = ""
	}
	return reason
}

func (k *filterKeeper) run(ctx context.Context) {
	timer := time.NewTicker(2 * time.Minute)
	defer timer.Stop()
	for {
		k.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
