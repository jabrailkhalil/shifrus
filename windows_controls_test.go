package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"shifrus/internal/browser"
)

type testStore struct {
	current int
	locked  bool
	fail    bool
	writes  int
	before  func()
}

func (s *testStore) managed(settingSpec) (bool, error) { return s.locked, nil }
func (s *testStore) read(settingSpec) (int, error)     { return s.current, nil }
func (s *testStore) replace(spec settingSpec, from, to int) error {
	if s.before != nil {
		s.before()
	}
	if s.fail {
		return errors.New("denied")
	}
	if s.current != from {
		return errMismatch
	}
	s.current = to
	s.writes++
	return nil
}
func action(name, id string, v int) changeRequest { return changeRequest{name, id, &v} }
func testControls(t *testing.T, initial int) (*controls, *testStore) {
	t.Helper()
	store := &testStore{current: initial}
	return &controls{store: store, historyFile: filepath.Join(t.TempDir(), "undo.json")}, store
}
func TestPreferencesRoundTrip(t *testing.T) {
	for _, spec := range preferences {
		t.Run(spec.id, func(t *testing.T) {
			for _, original := range []int{-1, 1 - spec.limited} {
				c, store := testControls(t, original)
				if c.run(changeRequest{Action: "read"}).Error != "" || store.writes != 0 {
					t.Fatal("read changed a setting")
				}
				store.before = func() {
					h, err := c.load()
					if v, ok := h.Before[spec.id]; err != nil || !ok || v != original {
						t.Fatal("missing undo before mutation")
					}
				}
				if r := c.run(action("limit", spec.id, original)); r.Error != "" || store.current != spec.limited {
					t.Fatal(r)
				}
				after := &controls{store: store, historyFile: c.historyFile}
				if r := after.run(action("restore", spec.id, spec.limited)); r.Error != "" || store.current != original {
					t.Fatal(r)
				}
				if store.writes != 2 {
					t.Fatal("extra writes")
				}
				h, _ := after.load()
				if len(h.Before) != 0 {
					t.Fatal("stale undo")
				}
			}
		})
	}
}

func TestPreferencesGuardRails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		orig   int
		locked bool
		req    changeRequest
	}{
		{"already private", 0, false, action("limit", "ads", 0)},
		{"not ours", 0, false, action("restore", "ads", 0)},
		{"policy", 1, true, action("limit", "ads", 1)},
		{"unknown value", 3, false, action("limit", "ads", 3)},
		{"stale UI", 1, false, action("limit", "ads", -1)},
		{"path injection", 1, false, action("limit", "../ads", 1)},
		{"no state", 1, false, changeRequest{Action: "limit", ID: "ads"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s := testControls(t, tc.orig)
			s.locked = tc.locked
			if r := c.run(tc.req); r.Error == "" || s.writes != 0 {
				t.Fatal(r)
			}
		})
	}
}
func TestExternalChangeNotOverwritten(t *testing.T) {
	c, s := testControls(t, -1)
	if c.run(action("limit", "ads", -1)).Error != "" {
		t.Fatal("limit")
	}
	s.current = 1
	if c.run(action("restore", "ads", 0)).Error != "changed" || s.current != 1 {
		t.Fatal("overwritten external preference")
	}
	if c.run(action("discard", "ads", 1)).Error != "" || s.writes != 1 || s.current != 1 {
		t.Fatal("undo discard wrote to registry")
	}
}
func TestNoWriteWhenHistoryUnsafe(t *testing.T) {
	for _, data := range []string{"{", "null", `{"version":1,"before":{"path":1}}`, `{"version":1,"before":{"ads":99}}`, strings.Repeat("a", 4097)} {
		c, s := testControls(t, 1)
		if err := os.WriteFile(c.historyFile, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if c.run(action("limit", "ads", 1)).Error != "history" || s.writes != 0 {
			t.Fatal("unsafe history")
		}
	}
}
func TestSimultaneousChanges(t *testing.T) {
	c, s := testControls(t, 1)
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func() { defer group.Done(); c.run(action("limit", "ads", 1)) }()
	}
	group.Wait()
	if s.writes != 1 {
		t.Fatalf("wrote %d times", s.writes)
	}
}
func TestPreferenceTransport(t *testing.T) {
	c, s := testControls(t, 1)
	const host = "127.0.0.1:23456"
	const origin = "http://" + host
	const actionBody = `{"action":"limit","id":"ads","expected":1}`
	handler := withSecurityMiddleware(c, host, origin, "test")
	for _, test := range []struct {
		method, from, token, content, body string
		code                               int
	}{
		{"POST", origin, "wrong", "application/json", actionBody, 401},
		{"GET", origin, "test", "application/json", actionBody, 405},
		{"POST", "https://example.test", "test", "application/json", actionBody, 403},
		{"POST", "", "test", "application/json", actionBody, 403},
		{"POST", origin, "test", "text/plain", actionBody, 403},
		{"POST", origin, "test", "application/json", actionBody + "{}", 400},
		{"POST", origin, "test", "application/json", `{"action":"limit","path":"anything"}`, 400},
		{"POST", origin, "test", "application/json", `{"action":"read"}`, 200},
	} {
		req := httptest.NewRequest(test.method, origin+"/api/privacy/controls", strings.NewReader(test.body))
		req.Header.Set("X-App-Token", test.token)
		req.Header.Set("Origin", test.from)
		req.Header.Set("Content-Type", test.content)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != test.code || s.writes != 0 {
			t.Fatal(test, w.Code)
		}
		if w.Code == 200 {
			var result changeResult
			if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != 4 {
				t.Fatal("missing preferences")
			}
		}
	}
}

func TestFailedWriteDoesNotOwnOtherProgramsChange(t *testing.T) {
	c, s := testControls(t, 1)
	s.fail = true
	if res := c.run(action("limit", "ads", 1)); res.Error != "write" || s.current != 1 {
		t.Fatal(res)
	}
	if r := c.run(changeRequest{Action: "read"}); r.Error != "" || r.Items[0].Status != "available" {
		t.Fatal(r)
	}
	s.fail = false
	s.before = func() { s.current = 0 }
	if r := c.run(action("limit", "ads", 1)); r.Error != "changed" || s.writes != 0 || r.Items[0].Status != "limited" {
		t.Fatal(r)
	}
}

func TestWebProfileRejectsURLArgument(t *testing.T) {
	app := appState{browsers: []browser.Browser{{ID: "chrome", Name: "Chrome"}}}
	for _, body := range []string{`{"browserId":"chrome","url":"file://x"}`, `{"browserId":"chrome","action":"run"}`, `{"browserId":"../browser"}`} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:123/api/privacy/claude", strings.NewReader(body))
		r.Header.Set("Origin", "http://"+r.Host)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.serveWeb(w, r.WithContext(context.Background()))
		if w.Code != 400 {
			t.Fatalf("bad request accepted %d", w.Code)
		}
	}
}
