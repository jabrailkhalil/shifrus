package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestQuitRestoresAllOwnedSettings(t *testing.T) {
	b, f := fixtureBasic(t)
	original := bytes.Clone(f.hosts)
	f.values["ads"] = 0 // pre-existing
	n := f.values["offers"]
	if changed := b.controls.run(changeRequest{ID: "offers", Action: "limit", Expected: &n}); changed.Error != "" {
		t.Fatal(changed)
	}
	v := configure(b, stepBasic(b, "status", basicView{}), "claude")
	v = stepBasic(b, "always", v)
	v = stepBasic(b, "apply", v)
	if !v.Enabled || !v.AlwaysOn || v.Error != "" {
		t.Fatal(v)
	}
	f.values["language"] = -1 // external change after activation
	if x := b.turnOffForExit(context.Background()); x != "" {
		t.Fatal(x)
	}
	if !bytes.Equal(f.hosts, original) || f.values["ads"] != 0 || f.values["language"] != -1 || f.values["usage"] != -1 || f.values["offers"] != n {
		t.Fatal(f.values)
	}
	h, err := b.controls.load()
	if err != nil || len(h.Before) != 0 || h.browserProtection() || h.claudeProtection() || h.AlwaysOn || h.QuickFilter != "" || !slices.Equal(h.Excluded, []string{"claude"}) || len(h.Selection) != len(shieldRules) {
		t.Fatal("state after exit", err)
	}
	if x := b.turnOffForExit(context.Background()); x != "" || f.prompts != 2 {
		t.Fatal(x, f.prompts)
	}
}
func TestQuitNeverAdoptsUnownedFilter(t *testing.T) {
	b, f := fixtureBasic(t)
	file, _ := shieldParse(f.hosts)
	f.hosts, _ = file.render([]string{shieldRules[0].Host})
	before := bytes.Clone(f.hosts)
	if x := b.turnOffForExit(context.Background()); x != "" || !bytes.Equal(f.hosts, before) || f.prompts != 0 {
		t.Fatal(x)
	}
}
func TestQuitFilterRejectionAndLateWrite(t *testing.T) {
	b, f := fixtureBasic(t)
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if !v.Enabled || v.Error != "" {
		t.Fatal(v)
	}
	f.deny = true
	g := exitGate{}
	asked := false
	deny := func(reason string) bool {
		asked = true
		if reason != "elevation" {
			t.Fatal(reason)
		}
		w := httptest.NewRecorder()
		g.guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("write during confirmation") })).ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
		if w.Code != 409 {
			t.Fatal(w.Code)
		}
		return false
	}
	if g.finish(context.Background(), b, deny) || !asked || g.closed {
		t.Fatal("declining exit must allow a retry")
	}
	if v = stepBasic(b, "status", basicView{}); !v.Enabled || v.Partial {
		t.Fatal(v)
	}
	f.deny = false
	if !g.finish(context.Background(), b, deny) || !g.closed {
		t.Fatal("exit did not complete")
	}
	w := httptest.NewRecorder()
	g.guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("late write") })).ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}
func TestQuitPreservesAnotherEditorsBlock(t *testing.T) {
	b, f := fixtureBasic(t)
	stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	file, _ := shieldParse(f.hosts)
	f.hosts, _ = file.render([]string{shieldRules[3].Host})
	before := bytes.Clone(f.hosts)
	if x := b.turnOffForExit(context.Background()); x != "changed" || !bytes.Equal(f.hosts, before) || f.prompts != 1 {
		t.Fatal(x)
	}
}
func TestQuitRetryAfterLockedSetting(t *testing.T) {
	b, f := fixtureBasic(t)
	stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	f.policy["offers"] = true
	if x := b.turnOffForExit(context.Background()); x != "changed" {
		t.Fatal(x)
	}
	if h, _ := b.controls.load(); len(h.Before) != 1 || !h.Quick["offers"] {
		t.Fatal("pending rollback lost")
	}
	f.policy["offers"] = false
	if x := b.turnOffForExit(context.Background()); x != "" || f.prompts != 2 || f.values["offers"] != -1 {
		t.Fatal(x)
	}
}
