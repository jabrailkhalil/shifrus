package main

import (
	"bytes"
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

func legacyFilter(t *testing.T, count int) (*filterKeeper, *privacyFixture) {
	t.Helper()
	b, f := fixtureBasic(t)
	selection := allShieldNames()[:count]
	file, err := shieldParse(f.hosts)
	if err != nil {
		t.Fatal(err)
	}
	f.hosts, err = file.render(selection)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := b.controls.load()
	h.Mode, h.Selection, h.QuickFilter = "on", selection, selectedDigest(selection)
	if err := b.controls.save(h); err != nil {
		t.Fatal(err)
	}
	return &filterKeeper{gate: &exitGate{}, basic: b, write: f.filter}, f
}

func TestBackgroundUpgradesReviewedLists(t *testing.T) {
	for _, n := range []int{139, 149} {
		k, f := legacyFilter(t, n)
		b := k.basic
		b.shield.apply = func(string, string) error { t.Fatal("background asked for elevation"); return errDenied }
		before := stepBasic(b, "status", basicView{})
		if before.Pending != len(shieldRules)-149 || before.Domains != n || !before.Partial || f.prompts != 0 {
			t.Fatal(before)
		}
		if result := k.check(t.Context()); result != "" {
			t.Fatal(result)
		}
		got, err := b.shield.read()
		if err != nil || len(got.view.Active) != n+len(shieldRules)-149 {
			t.Fatal("incorrect selection", err)
		}
		for i, r := range shieldRules {
			if slices.Contains(got.view.Active, r.Host) != (i < n || i >= 149) {
				t.Fatalf("wrong membership for %s", r.Host)
			}
		}
		h, _ := b.controls.load()
		if h.FilterCatalog != len(shieldRules) || h.FilterBase != shieldDigest(got.user) || h.QuickFilter != selectedDigest(got.view.Active) {
			t.Fatal("undo journal not updated")
		}
		if v := stepBasic(b, "sync", before); v.Error != "changed" {
			t.Fatal("stale sync accepted", v)
		}
		if result := k.check(t.Context()); result != "" || f.writes != 0 || f.prompts != 1 {
			t.Fatal("repeated write", result)
		}
	}
}

func TestBackgroundDeniedThenManualApproval(t *testing.T) {
	k, f := legacyFilter(t, 149)
	b := k.basic
	calls := 0
	k.write = func(string, string) error { calls++; return errDenied }
	initial := bytes.Clone(f.hosts)
	pending := stepBasic(b, "status", basicView{})
	if k.check(t.Context()) != "denied" || k.check(t.Context()) != "pending" || calls != 1 || f.prompts != 0 || !bytes.Equal(f.hosts, initial) {
		t.Fatal("denied background retry")
	}
	f.deny = true
	denied := stepBasic(b, "sync", pending)
	if denied.Error != "elevation" || denied.Pending == 0 || denied.Revision != pending.Revision {
		t.Fatal(denied)
	}
	f.deny = false
	ok := stepBasic(b, "sync", denied)
	if ok.Error != "" || ok.Pending != 0 || ok.Domains != len(shieldRules) || f.writes != 0 || f.prompts != 2 {
		t.Fatal(ok)
	}
	if v := stepBasic(b, "sync", ok); v.Error != "changed" || f.prompts != 2 {
		t.Fatal("redundant activation")
	}
}

func TestBackgroundHonorsIndependentAndDisabled(t *testing.T) {
	k, f := legacyFilter(t, 149)
	b := k.basic
	h, _ := b.controls.load()
	h.Mode = "off"
	h.AlwaysOn = true
	if err := b.controls.save(h); err != nil {
		t.Fatal(err)
	}
	if reason := k.check(t.Context()); reason != "" {
		t.Fatal(reason)
	}
	v := stepBasic(b, "status", basicView{})
	if v.Enabled || !v.AlwaysOn || v.Pending != 0 || f.prompts != 1 || f.writes != 0 {
		t.Fatal(v)
	}
	if err := b.turnOffForExit(t.Context()); err != "" {
		t.Fatal(err)
	}
	if reason := k.check(t.Context()); reason != "" || f.prompts != 2 {
		t.Fatal("reinstated after explicit exit")
	}
	if bytes.Contains(f.hosts, []byte(shieldTag)) {
		t.Fatal("exit did not roll back")
	}
}

func TestBackgroundNeverClaimsAnotherSelection(t *testing.T) {
	for _, mode := range []string{"pinned", "subset", "same size", "unowned", "manually edited", "foreign alias", "unreadable", "turned off", "empty"} {
		t.Run(mode, func(t *testing.T) {
			k, f := legacyFilter(t, 139)
			b := k.basic
			h, _ := b.controls.load()
			file, _ := b.shield.read()
			switch mode {
			case "pinned":
				h.FilterPinned = true
			case "subset":
				h.Selection = h.Selection[:80]
			case "same size":
				h.Selection[0] = shieldRules[140].Host
			case "unowned":
				h.QuickFilter = ""
			case "manually edited":
				f.hosts = bytes.Replace(f.hosts, []byte("0.0.0.0 "), []byte("0.0.0.1 "), 1)
			case "foreign alias":
				f.hosts = append(f.hosts, []byte("203.0.113.13 "+h.Selection[2]+"\r\n")...)
			case "unreadable":
				b.shield.read = func() (shieldFile, error) { return shieldFile{}, errDenied }
			case "turned off":
				h.Mode = "off"
			case "empty":
				h.Selection = []string{}
			}
			if mode == "subset" || mode == "same size" || mode == "empty" {
				h.QuickFilter = selectedDigest(h.Selection)
				var err error
				f.hosts, err = file.render(h.Selection)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := b.controls.save(h); err != nil {
				t.Fatal(err)
			}
			before := bytes.Clone(f.hosts)
			record, _ := os.ReadFile(b.controls.historyFile)
			k.check(t.Context())
			after, _ := os.ReadFile(b.controls.historyFile)
			if f.prompts+f.writes != 0 || !bytes.Equal(before, f.hosts) || !bytes.Equal(record, after) {
				t.Fatal("overwrote user choices")
			}
		})
	}
}

func TestBackgroundRestoresOnlyKnownBase(t *testing.T) {
	b, f := fixtureBasic(t)
	k := &filterKeeper{gate: &exitGate{}, basic: b, write: f.filter}
	base := bytes.Clone(f.hosts)
	start := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if start.Error != "" {
		t.Fatal(start)
	}
	on := bytes.Clone(f.hosts)
	f.hosts = append(bytes.Clone(base), []byte("# external manager\r\n")...)
	if k.check(t.Context()) != "" || f.prompts != 1 {
		t.Fatal("replaced other manager's file")
	}
	f.hosts = base
	if k.check(t.Context()) != "" || f.prompts != 2 || !bytes.Equal(on, f.hosts) {
		t.Fatal("did not restore known filter")
	}
	off := stepBasic(b, "undo", stepBasic(b, "status", basicView{}))
	if off.Error != "" || k.check(t.Context()) != "" || f.prompts != 3 || !bytes.Equal(f.hosts, base) {
		t.Fatal("reactivated", off)
	}
}

func TestBackgroundRespectsExitAndEditorLocks(t *testing.T) {
	k, f := legacyFilter(t, 149)
	k.basic.shield.mu.Lock()
	busy := k.check(t.Context())
	k.basic.shield.mu.Unlock()
	if busy != "busy" {
		t.Fatal(busy)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if k.check(ctx) != "closed" {
		t.Fatal("ignored cancellation")
	}
	k.gate.closed = true
	if k.check(t.Context()) != "closed" || f.prompts != 0 {
		t.Fatal("ran after exit")
	}
	done := make(chan struct{})
	go func() { k.run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("leaked worker")
	}
}

func TestFingerprintSelectionAfter150(t *testing.T) {
	const previous = 163
	for _, pinned := range []bool{false, true} {
		k, _ := legacyFilter(t, previous)
		b := k.basic
		h, err := b.controls.load()
		if err != nil {
			t.Fatal(err)
		}
		h.FilterCatalog, h.FilterPinned = previous, pinned
		if err := b.controls.save(h); err != nil {
			t.Fatal(err)
		}
		if result := k.check(t.Context()); result != "" {
			t.Fatal(result)
		}
		got, err := b.shield.read()
		if err != nil {
			t.Fatal(err)
		}
		for _, host := range []string{"s-cdn.anthropic.com", "cdn.siftscience.com", "openfpcdn.io", "fpjscdn.net"} {
			if slices.Contains(got.view.Active, host) == pinned {
				t.Fatalf("unexpected rule for %s after upgrade, pinned=%t", host, pinned)
			}
		}
	}
}

func TestClaudeServiceNamesNotBlocked(t *testing.T) {
	f, _ := shieldParse([]byte("# stock hosts\r\n"))
	data, err := f.render(allShieldNames())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"claude.ai", "api.anthropic.com", "platform.claude.com", "downloads.claude.ai", "assets.claude.ai", "releases.claude.com", "claudeusercontent.com", "auth.anthropic.com", "console.anthropic.com", "status.claude.com", "challenges.cloudflare.com", "login.microsoftonline.com", "accounts.google.com"} {
		if bytes.Contains(data, []byte(" "+host+"\r\n")) {
			t.Fatal("essential service blocked", host)
		}
	}
	for _, host := range []string{"s-cdn.anthropic.com", "api.eu.amplitude.com", "api-sr.amplitude.com", "api-sr.eu.amplitude.com", "rs.fullstory.com", "rs.eu1.fullstory.com", "api.gameanalytics.com", "events.eu1.segmentapis.com", "collect.analytics.unity3d.com", "www.clarity.ms", "d.clarity.ms", "bam.nr-data.net", "bam-cell.nr-data.net", "bam.eu01.nr-data.net", "bam.jp.nr-data.net"} {
		for _, prefix := range []string{"0.0.0.0 ", ":: "} {
			if bytes.Count(data, []byte(prefix+host+"\r\n")) != 1 {
				t.Fatal("collector not covered", host)
			}
		}
	}
}

func TestBackgroundCannotRaceExit(t *testing.T) {
	k, f := legacyFilter(t, 149)
	started, release := make(chan struct{}), make(chan struct{})
	k.write = func(rev, mask string) error {
		close(started)
		<-release
		return f.filter(rev, mask)
	}
	done := make(chan string, 1)
	go func() { done <- k.check(t.Context()) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	quit := make(chan bool, 1)
	go func() { quit <- k.gate.finish(t.Context(), k.basic, func(string) bool { return false }) }()
	close(release)
	select {
	case ok := <-quit:
		if !ok {
			t.Fatal("exit did not roll back")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("exit stuck")
	}
	if reason := <-done; reason != "" {
		t.Fatal(reason)
	}
	if k.check(t.Context()) != "closed" || bytes.Contains(f.hosts, []byte(shieldTag)) {
		t.Fatal("worker reinstalled after exit")
	}
}

func TestBackgroundEditorSubsetSurvivesRestart(t *testing.T) {
	k, f := legacyFilter(t, 149)
	b := k.basic
	s := stepBasic(b, "status", basicView{})
	custom := allShieldNames()[:139]
	editFilter(t, b, shieldRequest{"save", s.Revision, custom}, 200)
	restartSwitch(b, f)
	before := bytes.Clone(f.hosts)
	if reason := k.check(t.Context()); reason != "" || !bytes.Equal(before, f.hosts) {
		t.Fatal("explicit subset expanded", reason)
	}
	s = stepBasic(b, "status", basicView{})
	if s.Pending != 0 || s.Domains != 139 {
		t.Fatal(s)
	}
	off := stepBasic(b, "undo", s)
	if v := stepBasic(b, "apply", off); v.Error != "" || v.Domains != 139 || v.Pending != 0 {
		t.Fatal(v)
	}
}

func TestBackgroundInactiveOldDefaultsOnlyUpgradeAtActivation(t *testing.T) {
	k, f := legacyFilter(t, 149)
	b := k.basic
	off := stepBasic(b, "undo", stepBasic(b, "status", basicView{}))
	if off.Enabled || off.Error != "" || k.check(t.Context()) != "" || bytes.Contains(f.hosts, []byte(shieldTag)) {
		t.Fatal("off changed", off)
	}
	on := stepBasic(b, "apply", off)
	if on.Error != "" || on.Domains != len(shieldRules) || on.Pending != 0 || f.prompts != 2 {
		t.Fatal(on)
	}
}

func TestBackgroundRetryNeverMasksConflict(t *testing.T) {
	k, f := legacyFilter(t, 149)
	k.write = func(rev, mask string) error {
		f.hosts = append(f.hosts, []byte("# an edit during the write\r\n")...)
		return f.filter(rev, mask)
	}
	if reason := k.check(t.Context()); reason != "changed" {
		t.Fatal(reason)
	}
	v := stepBasic(k.basic, "status", basicView{})
	if v.Domains != 149 || v.Pending == 0 || !bytes.Contains(f.hosts, []byte("an edit during")) {
		t.Fatal("concurrent edit lost", v)
	}
	k.write = f.filter
	if reason := k.check(t.Context()); reason != "" || !bytes.Contains(f.hosts, []byte("an edit during")) {
		t.Fatal("retry lost edit", reason)
	}
}
