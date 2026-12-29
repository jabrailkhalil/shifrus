package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shifrus/desktop/web"
)

func TestPanelInvitationIsSingleUse(t *testing.T) {
	a, err := newPanelAccess(false)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:23456"
	const host = "127.0.0.1:23456"
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	handler := a.protect(inner, host, origin)
	invite := func() string {
		url, err := a.invite(origin+"/#panel", false)
		if err != nil {
			t.Fatal(err)
		}
		key, found := strings.CutPrefix(url, origin+"/#panel=")
		if !found || len(key) != 64 || key == a.api || key == a.reopen {
			t.Fatal("invitation format")
		}
		return key
	}
	exchange := func(method, from, code string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+"/api/panel-session", nil)
		if from != "" {
			r.Header.Set("Origin", from)
		}
		r.Header.Set("X-Panel-Invite", code)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	first := invite()
	second := invite()
	for _, tc := range [][3]string{{"GET", origin, second}, {"POST", "", second}, {"POST", "https://example.test", second}, {"POST", origin, first}, {"POST", origin, a.reopen}} {
		if w := exchange(tc[0], tc[1], tc[2]); w.Code != 403 || strings.Contains(w.Body.String(), a.api) {
			t.Fatal("unexpected session response")
		}
	}
	var wg sync.WaitGroup
	var successes atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := exchange("POST", origin, second)
			if w.Code == 200 && strings.Contains(w.Body.String(), a.api) && w.Header().Get("Cache-Control") == "no-store" {
				successes.Add(1)
			} else if w.Code != 403 {
				t.Error("wrong credential response")
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatal("invitation was not consumed once")
	}
	old := invite()
	a.until = time.Now().Add(-time.Second)
	if exchange("POST", origin, old).Code != 403 {
		t.Fatal("expired invitation accepted")
	}
}

func TestActivationIsNotAPIControl(t *testing.T) {
	a, err := newPanelAccess(false)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:23456"
	const host = "127.0.0.1:23456"
	handler := a.protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), host, origin)
	for _, tc := range []struct {
		method, path, key, site string
		want                    int
	}{
		{"GET", "/api/events", a.api, "same-origin", 204},
		{"GET", "/api/events?token=old", a.api, "same-origin", 401},
		{"POST", "/api/open-ui", a.reopen, "", 204},
		{"GET", "/api/state", a.reopen, "", 401},
		{"GET", "/api/events", a.reopen, "", 401},
		{"POST", "/api/privacy/basic", a.reopen, "", 401},
		{"POST", "/api/update", a.reopen, "", 401},
		{"POST", "/api/launch", a.api, "cross-site", 403},
		{"POST", "/api/launch", a.api, "same-site", 403},
	} {
		r := httptest.NewRequest(tc.method, origin+tc.path, nil)
		r.Header.Set("X-App-Token", tc.key)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s got %d", tc.method, tc.path, w.Code)
		}
		if w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Fatal("missing isolation headers")
		}
	}
	html, err := fs.ReadFile(web.Assets, "index.html")
	if err != nil || strings.Contains(string(html), "app-token") || strings.Contains(string(html), "__APP_TOKEN__") {
		t.Fatal("public document must contain no API credentials")
	}
}
func TestHeadlessKeyRequiresExplicitConfiguration(t *testing.T) {
	t.Setenv("SHIFRUS_API_TOKEN", "short")
	if _, err := newPanelAccess(true); err == nil {
		t.Fatal("invalid configuration")
	}
	t.Setenv("SHIFRUS_API_TOKEN", strings.Repeat("a", 64))
	a, err := newPanelAccess(true)
	if err != nil || a.api != strings.Repeat("a", 64) || a.reopen != "" || a.claim("") {
		t.Fatal("unexpected headless access")
	}
}
