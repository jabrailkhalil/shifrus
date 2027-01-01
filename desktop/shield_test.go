package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func allShieldNames() []string {
	a := make([]string, 0, len(shieldRules))
	for _, r := range shieldRules {
		a = append(a, r.Host)
	}
	return a
}
func TestRuleScope(t *testing.T) {
	for _, r := range shieldRules {
		if !validEndpoint(r.Host) || !strings.Contains(" measurement app ads ", " "+r.Group+" ") {
			t.Fatal(r)
		}
		for _, suffix := range []string{"claude.ai", "claude.com", "anthropic.com", "anthropic.net", "claudeusercontent.com", "anthropicusercontent.com", "claudemcpcontent.com", "microsoft.com", "windows.com", "windowsupdate.com", "github.com", "cloudflare.com", "hcaptcha.com", "storage.googleapis.com", "login.microsoftonline.com", "apple.com", "openai.com", "chatgpt.com", "accounts.google.com", "login.live.com", "localhost", "local", "example", "invalid"} {
			if suffix == "anthropic.com" && r.Host == "s-cdn.anthropic.com" && r.Group == "app" {
				continue
			}
			if r.Host == suffix || strings.HasSuffix(r.Host, "."+suffix) {
				t.Fatal("unexpected service", r.Host)
			}
		}
	}
	m, err := shieldMask(allShieldNames())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := shieldDecode(m)
	if err != nil || len(decoded) != len(shieldRules) {
		t.Fatal("round-trip")
	}
	if _, err = shieldMask([]string{"api.anthropic.com"}); err == nil {
		t.Fatal("arbitrary host accepted")
	}
}
func TestShieldPreservesAliasesAndFormatting(t *testing.T) {
	for _, s := range []string{"", "no final newline", "\xef\xbb\xbf# Ничего не менять\n", "\r\n\r\n", "# \xff\x99\r\n", "127.0.0.1 localhost\n::1 localhost\n"} {
		f, err := shieldParse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		b, err := f.render(allShieldNames())
		if err != nil {
			t.Fatal(err)
		}
		g, err := shieldParse(b)
		if err != nil || len(g.view.Active) != len(shieldRules) {
			t.Fatal("read")
		}
		same, _ := g.render(allShieldNames())
		if !bytes.Equal(b, same) {
			t.Fatal("duplicated rules")
		}
		off, err := g.render(nil)
		if err != nil || string(off) != s {
			t.Fatal("byte changes")
		}
	}
	initial := "\xef\xbb\xbf192.0.2.1 custom.local  MC.YANDEX.RU. # mc.yandex.com\n"
	f, err := shieldParse([]byte(initial))
	if err != nil || len(f.view.Existing) != 1 || f.view.Existing[0] != "mc.yandex.ru" {
		t.Fatal("alias")
	}
	if _, err = f.render([]string{"mc.yandex.ru"}); err != errChoice {
		t.Fatal("overrode a custom alias")
	}
	allowed, err := f.render([]string{"mc.yandex.com"})
	if err != nil {
		t.Fatal(err)
	}
	later := "192.0.2.1 later.test\n"
	parsed, err := shieldParse(append(allowed, []byte(later)...))
	if err != nil || string(parsed.user) != initial+later {
		t.Fatal("other edits lost")
	}
}
func TestShieldStopsOnUnexpectedEdits(t *testing.T) {
	f, _ := shieldParse([]byte("original\n"))
	b, _ := f.render([]string{"mc.yandex.ru"})
	for _, s := range []string{string(b) + string(b), string(b[:len(b)-7]), strings.Replace(string(b), "0.0.0.0", "9.9.9.9", 1), strings.Replace(string(b), ":: ", "# new\r\n:: ", 1), "# Shifrus tracking filter", "\xff\xfe#\x00", strings.Repeat("x", shieldMax+1)} {
		if _, err := shieldParse([]byte(s)); err == nil {
			t.Fatal("accepted conflicting data")
		}
	}
	for _, v := range [][]string{{"foo.test\n192.0.2.1 x"}, {"localhost"}, {"0.0.0.0"}, {"mc.yandex.ru", "mc.yandex.ru"}} {
		if _, err := f.render(v); err == nil {
			t.Fatal("unsafe input", v)
		}
	}
}
func TestShieldAPI(t *testing.T) {
	original := []byte("# Private comment\r\n192.0.2.123 employee.corp\r\n")
	data := original
	writes := 0
	c, _ := testControls(t, -1)
	h, _ := c.load()
	h.Mode = "on"
	if err := c.save(h); err != nil {
		t.Fatal(err)
	}
	s := shieldService{controls: c, read: func() (shieldFile, error) { return shieldParse(data) }, apply: func(revision, mask string) error {
		if revision != shieldDigest(data) {
			return errConflict
		}
		names, err := shieldDecode(mask)
		if err != nil {
			return err
		}
		f, _ := shieldParse(data)
		next, err := f.render(names)
		if err != nil {
			return err
		}
		data = next
		writes++
		return nil
	}}
	root := "http://127.0.0.1:23456"
	invoke := func(body, origin, token string, want int) shieldView {
		t.Helper()
		r := httptest.NewRequest("POST", root+"/api/privacy/shield", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-App-Token", token)
		w := httptest.NewRecorder()
		withSecurityMiddleware(&s, "127.0.0.1:23456", root, "correct").ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal("status", w.Code, want)
		}
		for _, v := range []string{"192.0.2.123", "employee.corp", "Private comment"} {
			if strings.Contains(w.Body.String(), v) {
				t.Fatal("user entry leaked")
			}
		}
		var result shieldView
		if w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid reply")
		}
		return result
	}
	read := `{"action":"status"}`
	current := invoke(read, root, "correct", 200)
	submit := `{"action":"save","revision":"` + current.Revision + `","selected":["mc.yandex.ru"]}`
	invoke(submit, root, "", 401)
	invoke(submit, "https://external.test", "correct", 403)
	invoke(submit, "", "correct", 403)
	invoke(strings.Replace(submit, "mc.yandex.ru", "claude.ai", 1), root, "correct", 400)
	invoke(`{"action":"save","path":"hosts"}`, root, "correct", 400)
	invoke(`{"action":"disable"}`, root, "correct", 409)
	if writes != 0 {
		t.Fatal("unauthorized edit")
	}
	active := invoke(submit, root, "correct", 200)
	if len(active.Active) != 1 || writes != 1 {
		t.Fatal("activation")
	}
	invoke(submit, root, "correct", 409)
	invoke(`{"action":"disable","revision":"`+active.Revision+`"}`, root, "correct", 200)
	if writes != 2 || !bytes.Equal(original, data) {
		t.Fatal("disable")
	}
}
