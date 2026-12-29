//go:build darwin && cgo

package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMacPanelRecovery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	access, err := newPanelAccess(false)
	if err != nil {
		t.Fatal(err)
	}
	source := &macPanelSource{ctx: ctx, access: access, origin: "http://127.0.0.1:49189"}
	invite := func(recovery bool) string {
		t.Helper()
		code, ok := strings.CutPrefix(source.entry(recovery), source.origin+"/#open=")
		if !ok || len(code) != 64 || access.until.IsZero() {
			t.Fatal("expected a short-lived native invitation")
		}
		return code
	}
	first := invite(false)
	if !access.claim(first) || access.claim(first) {
		t.Fatal("initial invitation must work once")
	}
	fresh := invite(true)
	if fresh == first || access.claim(first) || source.entry(true) != "" || !access.claim(fresh) {
		t.Fatal("automatic recovery must issue a fresh invitation and suppress repeated crashes")
	}
	manual := invite(false)
	source.lastRecovery = time.Now().Add(-2 * time.Minute)
	later := invite(true)
	if access.claim(manual) || !access.claim(later) {
		t.Fatal("an unused invitation survived a later renderer replacement")
	}
	cancel()
	if source.entry(false) != "" {
		t.Fatal("an invitation was issued during shutdown")
	}
}

func TestMacPanelEntryRejectsOtherDestinations(t *testing.T) {
	source := &macPanelSource{ctx: context.Background(), access: &panelAccess{}}
	for _, origin := range []string{
		"https://127.0.0.1:8080", "http://localhost:8080", "http://127.0.0.1:0",
		"http://127.0.0.1:65536", "http://127.0.0.1:8080@other.test",
		"http://127.0.0.1:8080/", "http://127.0.0.1:8080?next=1",
		"http://127.0.0.1:8080#open=old",
	} {
		source.origin = origin
		if source.entry(false) != "" || source.access.invitation != "" {
			t.Fatal("non-listener destination accepted")
		}
	}
}
