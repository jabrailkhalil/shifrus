package main

import (
	"context"
	"net/http"
	"sync"
)

// All writes made from the panel share this gate. A click already in flight
// finishes before rollback. No late HTTP write may re-enable a setting.
type exitGate struct {
	mu     sync.RWMutex
	closed bool
}

func (g *exitGate) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.RLock()
		defer g.mu.RUnlock()
		if g.closed {
			http.Error(w, "closing", http.StatusConflict)
			return
		}
		h.ServeHTTP(w, r)
	})
}
func (g *exitGate) finish(ctx context.Context, b *basicProtection, acceptFailure func(string) bool) bool {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return false
	}
	g.closed = true
	g.mu.Unlock()
	// Reject new writes while an elevation or failure prompt is showing.
	// Never hold the gate lock across a native callback.
	reason := b.turnOffForExit(ctx)
	if reason == "" || acceptFailure(reason) {
		return true
	}
	g.mu.Lock()
	g.closed = false
	g.mu.Unlock()
	return false
}

// Explicit Exit includes the independent filter and settings changed in
// Tools. Reading hosts alone is NOT evidence that this user owns a block.
func (b *basicProtection) turnOffForExit(ctx context.Context) string {
	b.shield.mu.Lock()
	defer b.shield.mu.Unlock()
	c := b.controls
	c.mu.Lock()
	defer c.mu.Unlock()
	h, err := c.load()
	if err != nil {
		return "history"
	}
	if !h.switchEnabled() && !h.AlwaysOn && h.QuickFilter == "" && len(h.Before) == 0 {
		return ""
	}
	if ctx.Err() != nil {
		return "busy"
	}
	next := h
	next.Mode = "off"
	next.AlwaysOn = false
	if h.QuickFilter != "" {
		file, err := b.shield.read()
		if err != nil {
			return shieldError(err)
		}
		if len(file.view.Active) > 0 && selectedDigest(file.view.Active) != h.QuickFilter {
			return "changed"
		}
		if next.Selection == nil && len(file.view.Active) > 0 {
			next.Selection = file.view.Active
		}
		s := protectionState{history: h, file: file}
		// saveFilter verifies the result before committing the new mode. A
		// declined elevation leaves the original settings available for retry.
		if reason := b.saveFilter(ctx, s, next, false); reason != "" {
			return reason
		}
	} else if c.save(next) != nil {
		return "history"
	}
	var issue string
	for _, spec := range preferences {
		if _, owned := h.Before[spec.id]; !owned {
			continue
		}
		current, err := c.load()
		if err != nil {
			return "history"
		}
		v := c.inspect(spec, current)
		switch v.Status {
		case "external":
			// Keep the new value and forget our superseded undo record.
			if e := c.apply(changeRequest{ID: spec.id, Action: "discard", Expected: &v.Value}, current); e != "" {
				issue = e
			}
		case "reversible":
			if e := c.apply(changeRequest{ID: spec.id, Action: "restore", Expected: &v.Value}, current); e != "" {
				issue = e
			}
		default:
			issue = "changed"
		}
	}
	if issue != "" {
		return issue
	}
	after, err := c.load()
	if err != nil {
		return "history"
	}
	if len(after.Before) != 0 || after.switchEnabled() || after.AlwaysOn || after.QuickFilter != "" {
		return "verify"
	}
	return ""
}
