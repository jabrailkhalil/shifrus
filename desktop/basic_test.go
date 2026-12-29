package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type privacyFixture struct {
	values          map[string]int
	policy          map[string]bool
	fail            string
	hosts           []byte
	writes, prompts int
	deny            bool
}

func (f *privacyFixture) read(s settingSpec) (int, error)     { return f.values[s.id], nil }
func (f *privacyFixture) managed(s settingSpec) (bool, error) { return f.policy[s.id], nil }
func (f *privacyFixture) replace(s settingSpec, from, to int) error {
	if f.fail == s.id {
		return os.ErrPermission
	}
	if f.values[s.id] != from {
		return errMismatch
	}
	f.values[s.id] = to
	f.writes++
	return nil
}
func (f *privacyFixture) filter(rev, mask string) error {
	f.prompts++
	if f.deny {
		return errElevation
	}
	if shieldDigest(f.hosts) != rev {
		return errConflict
	}
	selected, err := shieldDecode(mask)
	if err != nil {
		return err
	}
	before, err := shieldParse(f.hosts)
	if err != nil {
		return err
	}
	f.hosts, err = before.render(selected)
	return err
}
func fixtureBasic(t *testing.T) (*basicProtection, *privacyFixture) {
	t.Helper()
	f := &privacyFixture{values: map[string]int{"ads": 1, "offers": -1, "language": 0, "usage": -1}, policy: map[string]bool{}, hosts: []byte("# untouched\r\n192.0.2.1 example.org\r\n")}
	c := &controls{store: f, historyFile: filepath.Join(t.TempDir(), "undo.json")}
	s := &shieldService{read: func() (shieldFile, error) { return shieldParse(f.hosts) }, apply: f.filter, controls: c}
	return &basicProtection{c, s}, f
}
func stepBasic(b *basicProtection, action string, prev basicView) basicView {
	return b.run(context.Background(), basicRequest{Action: action, Revision: prev.Revision})
}
func TestBasicRoundTrip(t *testing.T) {
	b, f := fixtureBasic(t)
	orig := bytes.Clone(f.hosts)
	v := stepBasic(b, "status", basicView{})
	if v.CanUndo || !v.CanApply || v.Domains != len(shieldRules) || f.writes+f.prompts != 0 {
		t.Fatal(v)
	}
	v = stepBasic(b, "apply", v)
	if v.Error != "" || !v.CanUndo || v.CanApply || f.writes != 4 || f.prompts != 1 {
		t.Fatal(v)
	}
	v = stepBasic(b, "apply", v)
	if f.writes != 4 || f.prompts != 1 {
		t.Fatal("repeat write")
	}
	// Undo rights persist across a restart. Unrelated new entries must survive.
	b.controls = &controls{store: f, historyFile: b.controls.historyFile}
	f.hosts = append(f.hosts, []byte("# another tool\r\n")...)
	if stepBasic(b, "undo", v).Error != "changed" {
		t.Fatal("stale click")
	}
	v = stepBasic(b, "status", basicView{})
	v = stepBasic(b, "undo", v)
	if v.Error != "" || v.CanUndo || !v.CanApply || f.writes != 8 || f.prompts != 2 || !bytes.Equal(f.hosts, append(orig, []byte("# another tool\r\n")...)) {
		t.Fatal(v)
	}
	if f.values["ads"] != 1 || f.values["language"] != 0 || f.values["usage"] != -1 || f.values["offers"] != -1 {
		t.Fatal(f.values)
	}
}
func TestBasicRespectsExceptionsAndManualSettings(t *testing.T) {
	b, f := fixtureBasic(t)
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render([]string{shieldRules[0].Host})
	before := bytes.Clone(f.hosts)
	f.values["ads"] = 0
	f.policy["offers"] = true
	if r := b.controls.run(action("limit", "usage", -1)); r.Error != "" {
		t.Fatal(r)
	}
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if v.Error != "" || v.Domains != 1 || v.Filter != "limited" || v.CanApply || !v.CanUndo || f.prompts != 0 || f.writes != 2 {
		t.Fatal(v)
	}
	v = stepBasic(b, "undo", v)
	if v.Error != "" || v.CanUndo || f.values["ads"] != 0 || f.values["offers"] != -1 || f.values["usage"] != 0 || f.values["language"] != 0 || !bytes.Equal(f.hosts, before) {
		t.Fatal(v, f.values)
	}
}
func TestBasicProtectsExternalChanges(t *testing.T) {
	b, f := fixtureBasic(t)
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if !v.CanUndo {
		t.Fatal(v)
	}
	f.values["ads"] = 1
	if r := b.controls.run(action("restore", "language", 1)); r.Error != "" {
		t.Fatal(r)
	}
	if r := b.controls.run(action("limit", "language", 0)); r.Error != "" {
		t.Fatal(r)
	}
	parsed, _ := shieldParse(f.hosts)
	f.hosts, _ = parsed.render([]string{shieldRules[3].Host})
	v = stepBasic(b, "undo", stepBasic(b, "status", basicView{}))
	if v.Error != "" || v.CanUndo || f.values["ads"] != 1 || f.values["language"] != 1 || f.prompts != 1 || v.Domains != 1 || v.Filter != "limited" {
		t.Fatal(v, f.values)
	}
}
func TestBasicCancelAndRetry(t *testing.T) {
	b, f := fixtureBasic(t)
	f.deny = true
	v := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if v.Error != "elevation" || v.CanUndo || f.writes != 0 || f.prompts != 1 {
		t.Fatal(v)
	}
	h, err := b.controls.load()
	if err != nil || len(h.Before) != 0 || h.QuickFilter != "" {
		t.Fatal(h, err)
	}
	f.deny = false
	f.fail = "language"
	v = stepBasic(b, "apply", v)
	if v.Error != "write" || !v.CanApply || !v.CanUndo || f.writes != 3 || f.prompts != 2 {
		t.Fatal(v)
	}
	f.fail = ""
	v = stepBasic(b, "apply", v)
	if v.Error != "" || v.CanApply || f.writes != 4 || f.prompts != 2 {
		t.Fatal(v)
	}
	f.deny = true
	v = stepBasic(b, "undo", v)
	if v.Error != "elevation" || !v.CanUndo || f.writes != 4 || f.prompts != 3 {
		t.Fatal(v)
	}
}
func TestBasicSnapshotAndUndoHistory(t *testing.T) {
	b, f := fixtureBasic(t)
	v := stepBasic(b, "status", basicView{})
	f.values["usage"] = 0
	if stepBasic(b, "apply", v).Error != "changed" {
		t.Fatal("accepted changed setting")
	}
	b.shield.mu.Lock()
	if stepBasic(b, "apply", v).Error != "busy" {
		t.Fatal("parallel write")
	}
	b.shield.mu.Unlock()
	if err := os.WriteFile(b.controls.historyFile, []byte(`{"version":1,"before":{},"quick":{"ads":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if stepBasic(b, "apply", v).Error != "history" {
		t.Fatal("ignored invalid ownership")
	}
	if f.writes+f.prompts != 0 {
		t.Fatal("unexpected write")
	}
}
func TestBasicAPI(t *testing.T) {
	b, f := fixtureBasic(t)
	const origin = "http://127.0.0.1:23456"
	invoke := func(method, src, content string, code int) basicView {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/privacy/basic", strings.NewReader(content))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", src)
		r.Header.Set("X-App-Token", "test")
		w := httptest.NewRecorder()
		withSecurityMiddleware(b, "127.0.0.1:23456", origin, "test").ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(w.Code, code)
		}
		var v basicView
		if code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	invoke(http.MethodGet, origin, "", 405)
	invoke(http.MethodPost, "", `{"action":"apply"}`, 403)
	invoke(http.MethodPost, origin, `{"action":"apply"}`, 400)
	invoke(http.MethodPost, origin, `{"action":"status","path":"not allowed"}`, 400)
	invoke(http.MethodPost, origin, `{"action":"status"}{}`, 400)
	if f.writes+f.prompts != 0 {
		t.Fatal("unexpected write")
	}
	v := invoke(http.MethodPost, origin, `{"action":"status"}`, 200)
	applied := invoke(http.MethodPost, origin, `{"action":"apply","revision":"`+v.Revision+`"}`, 200)
	if !applied.CanUndo || applied.CanApply || f.writes != 4 || f.prompts != 1 {
		t.Fatal(applied)
	}
	invoke(http.MethodPost, origin, `{"action":"always"}`, 400)
	invoke(http.MethodPost, origin, `{"action":"linked","revision":"`+v.Revision+`"}`, 409)
	always := invoke(http.MethodPost, origin, `{"action":"always","revision":"`+applied.Revision+`"}`, 200)
	if !always.Enabled || !always.AlwaysOn || f.prompts != 1 || f.writes != 4 {
		t.Fatal(always)
	}
	off := invoke(http.MethodPost, origin, `{"action":"undo","revision":"`+always.Revision+`"}`, 200)
	if off.Enabled || !off.AlwaysOn || f.prompts != 1 || f.writes != 8 {
		t.Fatal(off)
	}
	linked := invoke(http.MethodPost, origin, `{"action":"linked","revision":"`+off.Revision+`"}`, 200)
	if linked.Enabled || linked.AlwaysOn || f.prompts != 2 || f.writes != 8 {
		t.Fatal(linked)
	}
}
