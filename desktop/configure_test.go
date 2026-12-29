package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func configure(b *basicProtection, v basicView, excluded ...string) basicView {
	return b.run(context.Background(), basicRequest{Action: "configure", Revision: v.Revision, Excluded: append([]string{}, excluded...)})
}

func TestConfigureOffExclusionsSurviveAndLimitNextSwitch(t *testing.T) {
	b, f := fixtureBasic(t)
	before := stepBasic(b, "status", basicView{})
	if before.Excluded == nil || len(before.Excluded) != 0 {
		t.Fatal(before)
	}
	original := bytes.Clone(f.hosts)
	off := configure(b, before, "usage", "browser", "ads")
	if off.Error != "" || off.Enabled || off.Partial || off.Revision == before.Revision || !slices.Equal(off.Excluded, []string{"ads", "usage", "browser"}) || f.prompts+f.writes != 0 || !bytes.Equal(original, f.hosts) {
		t.Fatal(off)
	}
	if stale := configure(b, before); stale.Error != "changed" || f.prompts+f.writes != 0 {
		t.Fatal(stale)
	}
	restartSwitch(b, f)
	on := stepBasic(b, "apply", off)
	if on.Error != "" || !on.Enabled || on.Partial || on.CanApply || !slices.Equal(on.Excluded, off.Excluded) || f.prompts != 1 || f.writes != 2 {
		t.Fatal(on)
	}
	if f.values["ads"] != 1 || f.values["usage"] != -1 || f.values["language"] != 1 || f.values["offers"] != 0 {
		t.Fatal(f.values)
	}
	h, err := b.controls.load()
	if err != nil || h.browserProtection() || len(h.Quick) != 2 || len(h.Before) != 2 {
		t.Fatal(err)
	}
	restored := stepBasic(b, "undo", on)
	if restored.Error != "" || restored.Enabled || restored.Partial || !slices.Equal(restored.Excluded, off.Excluded) || f.writes != 4 || f.prompts != 2 || !bytes.Equal(original, f.hosts) {
		t.Fatal(restored)
	}
}

func TestConfigureOnlyChangesRequestedOptions(t *testing.T) {
	b, f := fixtureBasic(t)
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	original := bytes.Clone(f.hosts)
	h, err := b.controls.load()
	if err != nil || !h.browserProtection() {
		t.Fatal("browser should be on by default")
	}
	first := configure(b, on, "language", "offers")
	if first.Error != "" || !first.Enabled || first.Partial || first.CanApply || f.prompts != 1 || f.writes != 6 || f.values["language"] != 0 || f.values["offers"] != -1 {
		t.Fatal(first, f.values)
	}
	if manual := b.controls.run(action("restore", "ads", 0)); manual.Error != "" {
		t.Fatal(manual)
	}
	now := stepBasic(b, "status", basicView{})
	browserOff := configure(b, now, "browser", "offers", "language")
	if browserOff.Error != "" || !browserOff.Partial || !browserOff.CanApply || f.writes != 7 || f.values["ads"] != 1 {
		t.Fatal(browserOff)
	}
	h, err = b.controls.load()
	if err != nil || h.browserProtection() {
		t.Fatal("browser exclusion was lost")
	}
	if repeated := configure(b, browserOff, "language", "offers", "browser"); repeated.Error != "" || repeated.Revision != browserOff.Revision || f.writes != 7 {
		t.Fatal(repeated)
	}
	complete := configure(b, browserOff, "ads")
	if complete.Error != "" || complete.Partial || complete.CanApply || f.writes != 9 || f.values["ads"] != 1 || f.values["language"] != 1 || f.values["offers"] != 0 || f.prompts != 1 || !bytes.Equal(original, f.hosts) {
		t.Fatal(complete)
	}
	h, err = b.controls.load()
	if err != nil || !h.browserProtection() {
		t.Fatal("browser should follow the switch again")
	}
}

func TestConfigureNeverTouchesManualOrExternalValues(t *testing.T) {
	b, f := fixtureBasic(t)
	f.values["ads"] = 0
	f.policy["offers"] = true
	if manual := b.controls.run(action("limit", "usage", -1)); manual.Error != "" {
		t.Fatal(manual)
	}
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if !on.Partial || f.writes != 2 {
		t.Fatal(on)
	}
	f.values["language"] = 0
	external := stepBasic(b, "status", basicView{})
	v := configure(b, external, "ads", "usage", "offers", "language")
	if v.Error != "" || !v.Enabled || v.Partial || v.CanApply || f.writes != 2 || f.prompts != 1 {
		t.Fatal(v)
	}
	h, err := b.controls.load()
	if err != nil || h.Quick["usage"] || h.Before["usage"] != -1 || f.values["ads"] != 0 || f.values["usage"] != 0 || f.values["language"] != 0 {
		t.Fatal(err, f.values)
	}
	again := configure(b, v)
	if again.Error != "" || !again.Partial || f.writes != 2 || f.prompts != 1 {
		t.Fatal(again)
	}
}

func TestConfigureRulesNeverPromptEvenWhenFilterIsMissing(t *testing.T) {
	b, f := fixtureBasic(t)
	original := bytes.Clone(f.hosts)
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	if !on.Enabled || f.prompts != 1 || f.writes != 4 {
		t.Fatal(on)
	}
	f.hosts = original
	missing := stepBasic(b, "status", basicView{})
	changed := configure(b, missing, "ads")
	if changed.Error != "" || !changed.Partial || !changed.Enabled || f.writes != 5 || f.prompts != 1 || !bytes.Equal(f.hosts, original) {
		t.Fatal(changed)
	}
	b.shield.read = func() (shieldFile, error) { return shieldFile{}, errDenied }
	failed := stepBasic(b, "status", basicView{})
	now := configure(b, failed, "ads", "offers")
	if now.Error != "" || !now.Partial || f.writes != 6 || f.prompts != 1 {
		t.Fatal(now)
	}
}

func TestConfigureRetryOnlyFailedSettings(t *testing.T) {
	b, f := fixtureBasic(t)
	on := stepBasic(b, "apply", stepBasic(b, "status", basicView{}))
	f.fail = "language"
	failed := configure(b, on, "language", "usage", "browser")
	if failed.Error != "write" || !slices.Equal(failed.Excluded, []string{"usage", "browser"}) || f.prompts != 1 || f.writes != 5 || f.values["language"] != 1 || f.values["usage"] != -1 {
		t.Fatal(failed, f.values)
	}
	f.fail = ""
	retry := configure(b, failed, "language", "usage", "browser")
	if retry.Error != "" || retry.Partial || len(retry.Excluded) != 3 || f.writes != 6 {
		t.Fatal(retry)
	}
	f.fail = "usage"
	failed = configure(b, retry)
	if failed.Error != "write" || !slices.Equal(failed.Excluded, []string{"usage"}) || f.writes != 7 || f.values["usage"] != -1 || f.values["language"] != 1 {
		t.Fatal(failed)
	}
	f.fail = ""
	retry = configure(b, failed)
	if retry.Error != "" || retry.Partial || retry.Excluded == nil || len(retry.Excluded) != 0 || f.writes != 8 || f.prompts != 1 {
		t.Fatal(retry)
	}
}

func TestConfigureBrowserWaitsForElevation(t *testing.T) {
	b, f := fixtureBasic(t)
	var history []bool
	b.shield.apply = func(rev, mask string) error {
		h, err := b.controls.load()
		if err != nil {
			t.Fatal(err)
		}
		history = append(history, h.browserProtection())
		return f.filter(rev, mask)
	}
	v := stepBasic(b, "status", basicView{})
	f.deny = true
	blocked := stepBasic(b, "apply", v)
	if blocked.Error != "elevation" || blocked.Enabled || f.writes != 0 {
		t.Fatal(blocked)
	}
	f.deny = false
	on := stepBasic(b, "apply", blocked)
	h, err := b.controls.load()
	if err != nil || !h.browserProtection() {
		t.Fatal(on)
	}
	off := stepBasic(b, "undo", on)
	h, err = b.controls.load()
	if err != nil || h.browserProtection() || !slices.Equal(history, []bool{false, false, true}) {
		t.Fatal(off, history)
	}
}

func TestConfigureTransportAndHistory(t *testing.T) {
	b, f := fixtureBasic(t)
	const host = "127.0.0.1:23456"
	const origin = "http://" + host
	invoke := func(body string, want int) basicView {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, origin+"/api/privacy/basic", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-App-Token", "test")
		w := httptest.NewRecorder()
		withSecurityMiddleware(b, host, origin, "test").ServeHTTP(w, r)
		var got basicView
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Excluded == nil {
			t.Fatal(w.Code, want, w.Body.String())
		}
		return got
	}
	base := invoke(`{"action":"status"}`, 200)
	prefix := `{"action":"configure","revision":"` + base.Revision + `"`
	for _, bad := range []string{`}`, `,"excluded":null}`, `,"excluded":["ads","ads"]}`, `,"excluded":["../../ads"]}`, `,"excluded":[{}]}`, `,"excluded":["browser"],"path":"no"}`} {
		invoke(prefix+bad, 400)
	}
	invoke(`{"action":"status","excluded":[]}`, 400)
	invoke(`{"action":"apply","revision":"`+base.Revision+`","excluded":[]}`, 400)
	v := invoke(prefix+`,"excluded":["claude","browser","usage"]}`, 200)
	if !slices.Equal(v.Excluded, []string{"usage", "browser", "claude"}) {
		t.Fatal(v)
	}
	invoke(prefix+`,"excluded":[]}`, 409)
	empty := invoke(`{"action":"configure","revision":"`+v.Revision+`","excluded":[]}`, 200)
	if len(empty.Excluded) != 0 || f.prompts+f.writes != 0 {
		t.Fatal(empty)
	}
	if err := os.WriteFile(b.controls.historyFile, []byte(`{"version":1,"before":{},"excluded":["not-supported"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := invoke(`{"action":"status"}`, 409); got.Error != "history" {
		t.Fatal(got)
	}
}

func TestClaudeExclusionIndependentOfCookies(t *testing.T) {
	b, f := fixtureBasic(t)
	check := func(v basicView, cookie, claude bool) {
		t.Helper()
		h, e := b.controls.load()
		if e != nil || v.Error != "" || v.Partial || h.browserProtection() != cookie || h.claudeProtection() != claude {
			t.Fatal(v, e)
		}
	}
	v := stepBasic(b, "status", basicView{})
	check(v, false, false)
	v = stepBasic(b, "apply", v)
	check(v, true, true)
	v = configure(b, v, "browser")
	check(v, false, true)
	v = configure(b, v, "claude")
	check(v, true, false)
	restartSwitch(b, f)
	check(stepBasic(b, "status", basicView{}), true, false)
	v = configure(b, v, "claude", "browser")
	check(v, false, false)
	v = configure(b, v)
	check(v, true, true)
	if f.prompts != 1 || f.writes != 4 {
		t.Fatal("browser switches changed unrelated options")
	}
	check(stepBasic(b, "undo", v), false, false)
}
