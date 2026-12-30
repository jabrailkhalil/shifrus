//go:build windows || darwin

package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"shifrus/internal/browser"
)

func TestFirefoxClockChannel(t *testing.T) {
	for _, tc := range []struct {
		value string
		good  bool
	}{
		{"example.org", true}, {"sub.example.org", true}, {"https://example.org", false}, {"example.org/secret", false},
		{"", false}, {"localhost", false}, {"127.0.0.1", false}, {"example.org:443", false}, {"a.b?q=1", false}, {"user@example.org", false}, {strings.Repeat("x", 64) + ".org", false},
	} {
		var frame bytes.Buffer
		_ = writeFirefoxFrame(&frame, map[string]string{"clock": "0123456789abcdef:" + tc.value})
		ack, q := readFirefoxPacket(&frame)
		if (q.host != "") != tc.good || ack.State != "" {
			t.Fatal(tc.value)
		}
	}
	for _, raw := range []string{`{"clock":"0123456789abcdef:ok.example","state":"on"}`, `{"clock":"0123456789abcdef:ok.example","clock":"0123456789abcdef:other.example"}`, `{"clock":"guess:ok.example"}`} {
		var frame bytes.Buffer
		_ = writeFirefoxFrame(&frame, json.RawMessage(raw))
		ack, q := readFirefoxPacket(&frame)
		if q.host != "" || ack.State != "" {
			t.Fatal("unexpected message")
		}
	}
	var frame bytes.Buffer
	_ = writeFirefoxFrame(&frame, map[string]string{"state": "on", "claude": "off"})
	ack, q := readFirefoxPacket(&frame)
	if q.host != "" || ack.State != "on" || ack.Claude != "off" {
		t.Fatal("broken heartbeat")
	}
}
func TestSetupActionAllowlist(t *testing.T) {
	a := &appState{}
	if setupBrowser(browser.Browser{Custom: true, ID: "firefox", Path: "C:/firefox.exe"}) {
		t.Fatal("unexpected browser")
	}
	for _, q := range []string{"unknown", "firefox&url=test", "file:///test", "firefox", "https://example.org", "releases/evil", "extension-folder&file=other", "extension-folder=/tmp", "extension-folder%00", "chromium-folder&file=other", "firefox-folder=/tmp", "chromium-folder%00"} {
		r := httptest.NewRequest("POST", "/api/setup?"+q, nil)
		r.Header.Set("Origin", "http://"+r.Host)
		w := httptest.NewRecorder()
		a.openSetup(w, r)
		if w.Code != 400 {
			t.Fatalf("unexpected action %s", q)
		}
	}
	for _, origin := range []string{"", "https://example.com", "http://example.com"} {
		r := httptest.NewRequest("POST", "/api/setup?chromium-folder", nil)
		if origin == "http://example.com" {
			r.ContentLength = 1
		}
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.openSetup(w, r)
		if w.Code != 400 {
			t.Fatalf("unexpected setup request for %s", origin)
		}
	}
}
