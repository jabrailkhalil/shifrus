package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestActivityOnlyLastSevenDaysAndNoPath(t *testing.T) {
	now := time.Unix(1758400293, 0)
	r := accessReport{Items: []sensorAccess{}}
	for _, diff := range []time.Duration{0, -2 * time.Minute, -activityLookback, -activityLookback - time.Second, time.Hour} {
		ticks := uint64(now.Add(diff).Unix())*10000000 + 116444736000000000
		r.add("C:#Users#Anonymous#Private#Mic\u202e.exe", true, "mic", ticks, now)
	}
	r.add("Example.Package_429783", false, "camera", 116444736000000000+uint64(now.Unix())*10000000, now)
	r.add("Unknown", true, "mic", 0, now)
	r.finish()
	if len(r.Items) != 4 || r.Items[0].App != "Example.Package" || r.Items[1].App != "Mic.exe" {
		t.Fatal(r)
	}
	for _, item := range r.Items {
		if item.When%60 != 0 {
			t.Fatal("too precise")
		}
	}
	b, err := json.Marshal(r)
	if err != nil || strings.ContainsAny(string(b), "#\\/") || strings.Contains(string(b), "Anonymous") {
		t.Fatal("path in result")
	}
	for _, name := range []string{"C:#Users#Anonymous", "\\private\\dir", "C:\\profile", "non.exe:secret"} {
		if activityApp(name, true) != "" {
			t.Fatal(name)
		}
	}
}
func TestBoundedActivity(t *testing.T) {
	r := accessReport{}
	for i := 0; i < 130; i++ {
		r.Items = append(r.Items, sensorAccess{"mic", "a.exe", int64(i)})
	}
	r.finish()
	if len(r.Items) != 120 || r.Items[0].When != 129 || !r.Partial {
		t.Fatal("not bounded")
	}
}
func TestAccessAndLaunchRequirePanel(t *testing.T) {
	s := &privacyTools{phase: "idle", ctx: context.Background(), picker: func(bool) (string, error) { t.Fatal("picker called"); return "", nil }}
	root := "http://127.0.0.1:7777"
	for _, tc := range []struct {
		id, method, from, body string
		code                   int
	}{
		{"isolate", "GET", root, "", 405}, {"isolate", "POST", "", "", 403},
		{"isolate", "POST", root, `{"action":"choose","path":"local","language":"en"}`, 400},
		{"isolate", "POST", root, `{"action":"choose","language":"en"} {}`, 400},
		{"isolate", "POST", root, `{"action":"start"}`, 400},
		{"isolate", "POST", root, `{"action":"stop"}`, 400},
		{"isolate", "POST", root, `{"action":"choose","language":"en","ticket":"replay"}`, 400},
		{"isolate", "POST", root, `{"action":"start","ticket":"random"}`, 200},
		{"activity", "POST", "http://foreign.invalid", "", 403},
		{"activity", "GET", root, "", 405}, {"activity", "POST", root, "query", 403},
	} {
		r := httptest.NewRequest(tc.method, root+"/api/privacy/"+tc.id, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", tc.from)
		w := httptest.NewRecorder()
		if tc.id == "activity" {
			serveActivity(w, r)
		} else {
			s.serveIsolation(w, r)
		}
		if w.Code != tc.code || s.done != nil || (tc.code == 200 && !strings.Contains(w.Body.String(), "expired")) {
			t.Fatal(tc, w.Code)
		}
	}
}
func TestChoiceMustStillMatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "change.exe")
	b := make([]byte, 128)
	copy(b, "MZ")
	b[60] = 64
	copy(b[64:], "PE")
	b[86] = 2
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	s := &privacyTools{phase: "idle", ctx: context.Background(), picker: func(bool) (string, error) { return path, nil }}
	x := s.choose(true)
	if x.Phase != "confirm" || x.Name != "change.exe" || x.Ticket == "" {
		t.Fatal(x.Phase)
	}
	if s.action("start", "invalid").Phase != "expired" || s.done != nil {
		t.Fatal("unconfirmed launch")
	}
	if s.action("discard", x.Ticket).Phase != "idle" || s.action("start", x.Ticket).Phase != "expired" {
		t.Fatal("old ticket")
	}
	x = s.choose(false)
	s.deadline = time.Now().Add(-1 * time.Second)
	if s.action("start", x.Ticket).Phase != "expired" || s.selected != nil {
		t.Fatal("expiry")
	}
	x = s.choose(false)
	b[len(b)-1] = 44
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, s.selected.ModTime(), s.selected.ModTime()); err != nil {
		t.Fatal(err)
	}
	if s.action("start", x.Ticket).Phase != "starting" {
		t.Fatal("unable to schedule")
	}
	if s.action("start", x.Ticket).Phase != "expired" {
		t.Fatal("ticket replay")
	}
	waitPhase(t, s, "changed")
}

func waitPhase(t *testing.T, s *privacyTools, want string) isolationReply {
	t.Helper()
	until := time.Now().Add(20 * time.Second)
	for {
		v := s.action("status", "")
		if v.Phase == want {
			return v
		}
		if time.Now().After(until) || (v.Phase != "starting" && v.Phase != "running" && v.Phase != "stopping") {
			t.Fatalf("want %s, got %s", want, v.Phase)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
func TestReadActivityEndpointRejectsForeignRequest(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/privacy/activity", serveActivity)
	r := httptest.NewRequest("POST", "http://localhost:9000/api/privacy/activity", nil)
	r.Header.Set("Origin", "http://localhost:9000")
	w := httptest.NewRecorder()
	withSecurityMiddleware(mux, "localhost:9000", "http://localhost:9000", "secret").ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("no token", w.Code)
	}
}
