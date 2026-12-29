package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

// Send real requests to both authenticated APIs. The backing hosts file and
// preferences are fixtures; no command can reach system hosts or live keys.
func editFilter(t *testing.T, b *basicProtection, req shieldRequest, want int) shieldSettings {
	t.Helper()
	const host = "127.0.0.1:23456"
	const origin = "http://" + host
	buf, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, origin+"/api/privacy/shield", bytes.NewReader(buf))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	r.Header.Set("X-App-Token", "test")
	w := httptest.NewRecorder()
	withSecurityMiddleware(b.shield, host, origin, "test").ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("edit %s got %d want %d", req.Action, w.Code, want)
	}
	var got shieldSettings
	if err = json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func readFilter(t *testing.T, b *basicProtection) shieldSettings {
	t.Helper()
	return editFilter(t, b, shieldRequest{Action: "status"}, 200)
}

func restartSwitch(b *basicProtection, f *privacyFixture) {
	c := &controls{store: f, historyFile: b.controls.historyFile}
	b.controls, b.shield.controls = c, c
}

func TestSwitchMigratesAllLegacyRulesWithoutWriting(t *testing.T) {
	b, f := fixtureBasic(t)
	f.values["ads"] = 0
	f.values["offers"] = 0
	original := bytes.Clone(f.hosts)
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render(allShieldNames())
	v := stepBasic(b, "status", basicView{})
	if v.Error != "" || !v.Enabled || !v.Partial || !v.CanUndo || !v.CanApply || v.AlwaysOn || v.Domains != len(shieldRules) {
		t.Fatal(v)
	}
	if _, err := os.Stat(b.controls.historyFile); !os.IsNotExist(err) || f.writes+f.prompts != 0 {
		t.Fatal("status made changes")
	}
	f.deny = true
	blocked := stepBasic(b, "undo", v)
	if blocked.Error != "elevation" || blocked.Revision != v.Revision || !blocked.Enabled || f.writes != 0 {
		t.Fatal(blocked)
	}
	f.deny = false
	off := stepBasic(b, "undo", blocked)
	if off.Error != "" || off.Enabled || off.Partial || off.AlwaysOn || off.Domains != len(shieldRules) || f.writes != 0 || !bytes.Equal(f.hosts, original) {
		t.Fatal(off)
	}
	restartSwitch(b, f)
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if on.Error != "" || !on.Enabled || on.Partial || on.Domains != len(shieldRules) || f.writes != 2 || f.prompts != 3 {
		t.Fatal(on)
	}
	off = stepBasic(b, "undo", on)
	if off.Error != "" || off.Enabled || f.values["ads"] != 0 || f.values["offers"] != 0 || f.values["usage"] != -1 || f.values["language"] != 0 || !bytes.Equal(f.hosts, original) {
		t.Fatal(off)
	}
}

func TestSwitchMigratesQuickSettingsAndCustomSelection(t *testing.T) {
	b, f := fixtureBasic(t)
	old := []string{shieldRules[2].Host, shieldRules[5].Host}
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render(old)
	f.values["usage"] = 0
	oldHistory, err := json.Marshal(map[string]any{"version": 1, "before": map[string]int{"usage": -1}, "quick": map[string]bool{"usage": true}, "quickFilter": selectedDigest(old)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(b.controls.historyFile, oldHistory, 0600); err != nil {
		t.Fatal(err)
	}
	v := stepBasic(b, "status", basicView{})
	if !v.Enabled || v.AlwaysOn || !v.CanUndo || !v.Partial || v.Domains != 2 {
		t.Fatal(v)
	}
	v = stepBasic(b, "undo", v)
	if v.Error != "" || v.Enabled || v.Domains != 2 || f.values["usage"] != -1 || f.writes != 1 {
		t.Fatal(v)
	}
	restartSwitch(b, f)
	if saved := readFilter(t, b); !slices.Equal(saved.Selected, old) || len(saved.Active) != 0 {
		t.Fatal("did not preserve old selection")
	}
	v = stepBasic(b, "apply", v)
	if v.Error != "" || !v.Enabled || v.Partial || v.Domains != 2 || f.prompts != 2 || selectedDigest(readFilter(t, b).Active) != selectedDigest(old) {
		t.Fatal(v)
	}
}

func TestSwitchIndependentAndLinkedModes(t *testing.T) {
	b, f := fixtureBasic(t)
	original := bytes.Clone(f.hosts)
	v := stepBasic(b, "status", basicView{})
	f.deny = true
	no := stepBasic(b, "always", v)
	if no.Error != "elevation" || no.AlwaysOn || no.Enabled || no.Revision != v.Revision || !bytes.Equal(f.hosts, original) {
		t.Fatal(no)
	}
	f.deny = false
	v = stepBasic(b, "always", no)
	if v.Error != "" || v.Enabled || !v.AlwaysOn || v.Partial || v.CanUndo || v.Filter != "limited" || f.writes != 0 || f.prompts != 2 {
		t.Fatal(v)
	}
	active := bytes.Clone(f.hosts)
	restartSwitch(b, f)
	v = stepBasic(b, "apply", v)
	if v.Error != "" || !v.Enabled || !v.AlwaysOn || v.Partial || f.writes != 4 || f.prompts != 2 {
		t.Fatal(v)
	}
	v = stepBasic(b, "linked", v)
	if v.Error != "" || !v.Enabled || v.AlwaysOn || f.writes != 4 || f.prompts != 2 || !bytes.Equal(f.hosts, active) {
		t.Fatal(v)
	}
	v = stepBasic(b, "always", v)
	v = stepBasic(b, "undo", v)
	if v.Error != "" || v.Enabled || !v.AlwaysOn || f.writes != 8 || f.prompts != 2 || !bytes.Equal(f.hosts, active) {
		t.Fatal(v)
	}
	f.deny = true
	no = stepBasic(b, "linked", v)
	if no.Error != "elevation" || !no.AlwaysOn || no.Enabled || v.Revision != no.Revision || f.writes != 8 || !bytes.Equal(f.hosts, active) {
		t.Fatal(no)
	}
	f.deny = false
	v = stepBasic(b, "linked", no)
	if v.Error != "" || v.Enabled || v.AlwaysOn || v.Partial || f.writes != 8 || f.prompts != 4 || !bytes.Equal(f.hosts, original) {
		t.Fatal(v)
	}
}

func TestSwitchSavesRulesWhileOff(t *testing.T) {
	b, f := fixtureBasic(t)
	initial := readFilter(t, b)
	if initial.AlwaysOn || initial.Enabled || len(initial.Active) > 0 || len(initial.Selected) != len(shieldRules) {
		t.Fatal("initial")
	}
	x, y := []string{shieldRules[0].Host}, []string{shieldRules[1].Host}
	stale := editFilter(t, b, shieldRequest{"save", initial.Revision, x}, 200)
	current := editFilter(t, b, shieldRequest{"save", stale.Revision, y}, 200)
	rejected := editFilter(t, b, shieldRequest{"save", stale.Revision, x}, 409)
	if rejected.Error != "changed" || current.Revision == stale.Revision || !slices.Equal(current.Selected, y) || len(current.Active) > 0 || f.prompts+f.writes != 0 {
		t.Fatal("stale edit or elevation")
	}
	if got := stepBasic(b, "always", basicView{Revision: stale.BasicRevision}); got.Error != "changed" {
		t.Fatal(got)
	}
	v := stepBasic(b, "apply", basicView{Revision: current.BasicRevision})
	if v.Error != "" || v.Domains != 1 || v.Partial || !v.Enabled || !slices.Equal(readFilter(t, b).Active, y) {
		t.Fatal(v)
	}
	f.deny = true
	denied := editFilter(t, b, shieldRequest{"save", v.Revision, x}, 409)
	if denied.Error != "elevation" || denied.Revision != v.Revision || !slices.Equal(denied.Selected, y) {
		t.Fatal("denied changed selection")
	}
	f.deny = false
	newRules := editFilter(t, b, shieldRequest{"save", v.Revision, x}, 200)
	if !slices.Equal(newRules.Active, x) || !newRules.Enabled || newRules.AlwaysOn || f.prompts != 3 {
		t.Fatal("manual edit detached the switch")
	}
	v = stepBasic(b, "undo", basicView{Revision: newRules.BasicRevision})
	restartSwitch(b, f)
	saved := readFilter(t, b)
	if v.Error != "" || v.Domains != 1 || v.Enabled || f.prompts != 4 || !slices.Equal(saved.Selected, x) || len(saved.Active) > 0 {
		t.Fatal(v)
	}
}

func TestSwitchEmptySelectionIsNotDefaults(t *testing.T) {
	b, f := fixtureBasic(t)
	first := readFilter(t, b)
	editFilter(t, b, shieldRequest{"save", first.Revision, nil}, 400)
	saved := editFilter(t, b, shieldRequest{"save", first.Revision, []string{}}, 200)
	if saved.Selected == nil || len(saved.Selected) != 0 || f.prompts != 0 || f.writes != 0 {
		t.Fatal("empty list not saved")
	}
	restartSwitch(b, f)
	off := stepBasic(b, "status", basicView{})
	if off.Error != "" || off.Domains != 0 || off.Filter != "empty" || off.Enabled || off.Partial {
		t.Fatal(off)
	}
	if got := stepBasic(b, "always", off); got.Error != "invalid" || got.AlwaysOn || f.prompts != 0 {
		t.Fatal(got)
	}
	on := stepBasic(b, "apply", off)
	if on.Error != "" || !on.Enabled || on.Partial || on.Domains != 0 || on.Filter != "empty" || f.prompts != 0 || f.writes != 4 {
		t.Fatal(on)
	}
	active := editFilter(t, b, shieldRequest{"save", on.Revision, []string{shieldRules[0].Host}}, 200)
	pinned := stepBasic(b, "always", basicView{Revision: active.BasicRevision})
	if pinned.Error != "" || !pinned.AlwaysOn || pinned.Domains != 1 || f.prompts != 1 {
		t.Fatal(pinned)
	}
	zero := editFilter(t, b, shieldRequest{"save", pinned.Revision, []string{}}, 200)
	if !zero.Enabled || zero.AlwaysOn || zero.Selected == nil || len(zero.Selected) > 0 || len(zero.Active) > 0 || f.prompts != 2 || f.writes != 4 {
		t.Fatal("empty list kept rules or changed Windows")
	}
	off = stepBasic(b, "undo", basicView{Revision: zero.BasicRevision})
	if off.Error != "" || off.Domains != 0 || off.Enabled || off.Filter != "empty" || f.prompts != 2 || f.writes != 8 {
		t.Fatal(off)
	}
}

func TestSwitchUnreadableFilterDoesNotTrapPreferences(t *testing.T) {
	b, f := fixtureBasic(t)
	original := bytes.Clone(f.hosts)
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	active := bytes.Clone(f.hosts)
	f.hosts = append(f.hosts, []byte("# Shifrus tracking filter manually edited\n")...)
	edited := bytes.Clone(f.hosts)
	if stale := stepBasic(b, "undo", v); stale.Error != "changed" || f.writes != 4 {
		t.Fatal(stale)
	}
	v = stepBasic(b, "status", basicView{})
	if !v.Partial || !v.Enabled || v.Filter != "unavailable" {
		t.Fatal(v)
	}
	v = stepBasic(b, "undo", v)
	if v.Error != "modified" || !v.Enabled || !v.Partial || !v.CanUndo || !bytes.Equal(edited, f.hosts) || f.prompts != 1 || f.writes != 8 {
		t.Fatal(v)
	}
	if f.values["ads"] != 1 || f.values["offers"] != -1 || f.values["language"] != 0 || f.values["usage"] != -1 {
		t.Fatal(f.values)
	}
	restartSwitch(b, f)
	f.hosts = active
	v = stepBasic(b, "undo", stepBasic(b, "status", basicView{}))
	if v.Error != "" || v.Enabled || f.prompts != 2 || f.writes != 8 || !bytes.Equal(f.hosts, original) {
		t.Fatal(v)
	}
}

func TestSwitchLegacyMigrationWaitsForReadableHosts(t *testing.T) {
	b, f := fixtureBasic(t)
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render(allShieldNames())
	read := b.shield.read
	b.shield.read = func() (shieldFile, error) { return shieldFile{}, errDenied }
	v := stepBasic(b, "status", basicView{})
	if v.Error != "" || v.Filter != "unavailable" || v.Enabled || !v.Partial {
		t.Fatal(v)
	}
	failed := stepBasic(b, "always", v)
	if failed.Error != "denied" || failed.AlwaysOn || f.writes != 0 || f.prompts != 0 {
		t.Fatal(failed)
	}
	v = stepBasic(b, "apply", v)
	if v.Error != "denied" || !v.Enabled || !v.Partial || f.writes != 4 || f.prompts != 0 {
		t.Fatal(v)
	}
	v = stepBasic(b, "undo", v)
	if v.Error != "denied" || v.Enabled || f.writes != 8 || f.prompts != 0 {
		t.Fatal(v)
	}
	b.shield.read = read
	v = stepBasic(b, "status", basicView{})
	if !v.Enabled || !v.Partial || v.Filter != "reversible" || !v.CanUndo {
		t.Fatal(v)
	}
}

func TestSwitchNoWriteAfterConflict(t *testing.T) {
	b, f := fixtureBasic(t)
	v := stepBasic(b, "status", basicView{})
	original := bytes.Clone(f.hosts)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	refused := b.run(ctx, basicRequest{Action: "always", Revision: v.Revision})
	if refused.Error != "changed" || f.writes+f.prompts != 0 || !bytes.Equal(original, f.hosts) {
		t.Fatal(refused)
	}
	b.shield.apply = func(string, string) error { return nil }
	failed := stepBasic(b, "apply", v)
	if failed.Error != "verify" || failed.Enabled || failed.AlwaysOn || failed.Revision != v.Revision || f.writes != 0 {
		t.Fatal(failed)
	}
}

func TestSwitchLegacyExceptionsStayIndependentUntilLinked(t *testing.T) {
	b, f := fixtureBasic(t)
	original := bytes.Clone(f.hosts)
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render([]string{shieldRules[0].Host})
	v := stepBasic(b, "status", basicView{})
	if v.Error != "" || v.Enabled || !v.AlwaysOn || v.Domains != 1 || v.CanUndo || v.Filter != "limited" {
		t.Fatal(v)
	}
	v = stepBasic(b, "linked", v)
	if v.Error != "" || v.Enabled || v.AlwaysOn || v.Domains != 1 || f.writes != 0 || f.prompts != 1 || !bytes.Equal(f.hosts, original) {
		t.Fatal(v)
	}
	restartSwitch(b, f)
	v = stepBasic(b, "apply", v)
	if v.Error != "" || !v.Enabled || v.Domains != 1 || f.writes != 4 || f.prompts != 2 {
		t.Fatal(v)
	}
}

func TestSwitchInterruptedRestoreCanRetry(t *testing.T) {
	b, f := fixtureBasic(t)
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	f.fail = "language"
	v = stepBasic(b, "undo", v)
	if v.Error != "write" || !v.Enabled || !v.CanUndo || !v.Partial || v.Filter != "available" || f.prompts != 2 || f.writes != 7 {
		t.Fatal(v)
	}
	f.fail = ""
	restartSwitch(b, f)
	v = stepBasic(b, "undo", stepBasic(b, "status", basicView{}))
	if v.Error != "" || v.Enabled || v.CanUndo || v.Partial || v.Filter != "available" || f.prompts != 2 || f.writes != 8 {
		t.Fatal(v)
	}
}

func TestSwitchUndoNeverReinstallsMissingIndependentFilter(t *testing.T) {
	b, f := fixtureBasic(t)
	before := bytes.Clone(f.hosts)
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	independent := stepBasic(b, "always", on)
	if !independent.AlwaysOn || independent.Error != "" || f.prompts != 1 {
		t.Fatal(independent)
	}
	f.hosts = before
	changed := stepBasic(b, "status", basicView{})
	if !changed.Partial || !changed.Enabled || !changed.AlwaysOn {
		t.Fatal(changed)
	}
	off := stepBasic(b, "undo", changed)
	if off.Error != "" || off.Enabled || !off.Partial || !off.AlwaysOn || f.writes != 8 || f.prompts != 1 || !bytes.Equal(f.hosts, before) {
		t.Fatal(off)
	}
}

func TestSwitchDoesNotClaimConcurrentFilterOnRefusal(t *testing.T) {
	b, f := fixtureBasic(t)
	off := stepBasic(b, "status", basicView{})
	b.shield.apply = func(rev, mask string) error {
		// A second application writes identical rules before the user declines.
		if err := f.filter(rev, mask); err != nil {
			t.Fatal(err)
		}
		return errElevation
	}
	blocked := stepBasic(b, "apply", off)
	if blocked.Error != "elevation" || blocked.Enabled || !blocked.Partial || f.writes != 0 || f.prompts != 1 {
		t.Fatal(blocked)
	}
	active := bytes.Clone(f.hosts)
	untouched := stepBasic(b, "undo", blocked)
	if untouched.Enabled || f.prompts != 1 || f.writes != 0 || !bytes.Equal(f.hosts, active) {
		t.Fatal(untouched)
	}
	editFilter(t, b, shieldRequest{"save", untouched.Revision, []string{}}, 409)
	if !bytes.Equal(f.hosts, active) || f.prompts != 1 {
		t.Fatal("overrode a filter installed outside this instance")
	}
}
