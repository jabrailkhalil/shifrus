//go:build windows || darwin

package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"shifrus/internal/routes"
)

func TestFirefoxAPILimits(t *testing.T) {
	b := fixtureFirefox(t)
	handler := withSecurityMiddleware(b, "127.0.0.1:8080", "http://127.0.0.1:8080", "test")
	const action = `{"action":"register"}`
	for _, tc := range []struct {
		method, origin, token, content, body string
		code                                 int
	}{
		{"GET", "http://127.0.0.1:8080", "test", "application/json", action, 405},
		{"POST", "http://127.0.0.1:8080", "unknown", "application/json", action, 401},
		{"POST", "http://example.test", "test", "application/json", action, 403},
		{"POST", "", "test", "application/json", action, 403},
		{"POST", "http://127.0.0.1:8080", "test", "text/plain", action, 403},
		{"POST", "http://127.0.0.1:8080", "test", "application/json", action + "{}", 400},
		{"POST", "http://127.0.0.1:8080", "test", "application/json", action + strings.Repeat(" ", 129), 400},
		{"POST", "http://127.0.0.1:8080", "test", "application/json", `{"action":"register","path":"bad"}`, 400},
		{"POST", "http://127.0.0.1:8080", "test", "application/json", `{"action":"status","action":"register"}`, 400},
		{"POST", "http://127.0.0.1:8080", "test", "application/json", `{"action":"status"}`, 200},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:8080/api/firefox", strings.NewReader(tc.body))
		r.Header.Set("X-App-Token", tc.token)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.content)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.code || b.current() || strings.Contains(w.Body.String(), "Shifrus.exe") {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func firefoxFrame(data string) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(data)))
	buf.WriteString(data)
	return buf.Bytes()
}

func TestFirefoxWireFormat(t *testing.T) {
	var out bytes.Buffer
	if writeFirefoxMode(&out, firefoxMode{Enabled: true}) != nil || !bytes.Equal(out.Bytes(), firefoxFrame(`{"enabled":true,"claude":false}`)) {
		t.Fatal(out.String())
	}
	for _, state := range []string{"on", "off", "blocked"} {
		if got := readFirefoxAck(bytes.NewReader(firefoxFrame(`{"state":"` + state + `"}`))); got != (firefoxAck{State: state}) {
			t.Fatal(got)
		}
		for _, claude := range []string{"on", "off", "blocked"} {
			got := readFirefoxAck(bytes.NewReader(firefoxFrame(`{"claude":"` + claude + `","state":"` + state + `"}`)))
			if got != (firefoxAck{State: state, Claude: claude}) {
				t.Fatal(got)
			}
		}
	}
	for _, raw := range []string{`{"state":"on","url":"bad"}`, `{"state":"on","state":"off"}`, `{"state":"run"}`, `{"State":"off"}`, `{"state":true}`, `{"state":"off"}null`, strings.Repeat(" ", 130),
		`{"state":"on","claude":"on","claude":"off"}`, `{"claude":"on"}`, `{"state":"on","claude":true}`, `{"state":"off","claude":"ok"}`, `{"state":"off","Claude":"on"}`} {
		if readFirefoxAck(bytes.NewReader(firefoxFrame(raw))) != (firefoxAck{}) {
			t.Fatal("accepted", raw)
		}
	}
	if readFirefoxAck(bytes.NewReader([]byte{255, 255, 255, 255})) != (firefoxAck{}) {
		t.Fatal("accepted oversized input")
	}
	if firefoxNativeEntry(nil) || firefoxNativeEntry([]string{"--no-ui"}) || !firefoxNativeEntry([]string{"unknown.json", "other"}) {
		t.Fatal("unexpected CLI handling")
	}
}

func TestFirefoxPortRoundTrip(t *testing.T) {
	b := fixtureFirefox(t)
	server, port := net.Pipe()
	defer port.Close()
	defer server.Close()
	if port.SetDeadline(time.Now().Add(4*time.Second)) != nil {
		t.Fatal("deadline")
	}
	var mode atomic.Int32
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b.servePort(server, server, func() (firefoxMode, bool) {
			v := mode.Load()
			return firefoxMode{Enabled: v&1 != 0, Claude: v&2 != 0}, v != -1
		}, 10*time.Millisecond, time.Second)
	}()
	exchange := func(enabled firefoxMode, reply string) {
		t.Helper()
		var want bytes.Buffer
		_ = writeFirefoxMode(&want, enabled)
		got := make([]byte, want.Len())
		if _, e := io.ReadFull(port, got); e != nil || !bytes.Equal(got, want.Bytes()) {
			t.Fatal(e, string(got))
		}
		if _, e := port.Write(firefoxFrame(reply)); e != nil {
			t.Fatal(e)
		}
	}
	wait := func(state firefoxAck) {
		t.Helper()
		end := time.Now().Add(900 * time.Millisecond)
		for time.Now().Before(end) {
			if b.acknowledged() == state {
				return
			}
			time.Sleep(3 * time.Millisecond)
		}
		t.Fatalf("expected %q got %q", state, b.acknowledged())
	}
	exchange(firefoxMode{}, `{"state":"off"}`)
	wait(firefoxAck{State: "off"})
	mode.Store(3)
	exchange(firefoxMode{Enabled: true, Claude: true}, `{"state":"on","claude":"on"}`)
	wait(firefoxAck{"on", "on"})
	// A conflicting response must immediately withdraw both confirmations.
	// An unsolicited duplicate cannot turn them back on.
	for _, raw := range []string{`{"state":"off","claude":"on"}`, `{"state":"on","claude":"on"}`} {
		if _, e := port.Write(firefoxFrame(raw)); e != nil {
			t.Fatal(e)
		}
		wait(firefoxAck{})
	}
	// A clock request cannot restore a revoked ACK or disclose a route.
	if _, e := port.Write(firefoxFrame(`{"clock":"0123456789abcdef:site.example"}`)); e != nil {
		t.Fatal(e)
	}
	want := firefoxFrame(`{"clock":"0123456789abcdef","status":"unknown","mask":0,"stamp":"0"}`)
	got := make([]byte, len(want))
	if _, e := io.ReadFull(port, got); e != nil || !bytes.Equal(got, want) {
		t.Fatal("unexpected response to unconfirmed clock request", e)
	}
	wait(firefoxAck{})
	mode.Store(2)
	exchange(firefoxMode{Claude: true}, `{"state":"off","claude":"on"}`)
	wait(firefoxAck{"off", "on"})
	mode.Store(1)
	exchange(firefoxMode{Enabled: true}, `{"state":"on","claude":"on"}`)
	// A stale site acknowledgement must not mark the new pair active.
	wait(firefoxAck{})
	if _, e := port.Write(firefoxFrame(`{"state":"on","claude":"blocked"}`)); e != nil {
		t.Fatal(e)
	}
	wait(firefoxAck{"on", "blocked"})
	mode.Store(-1)
	exchange(firefoxMode{}, `{"state":"off","claude":"off"}`)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("did not stop")
	}
	wait(firefoxAck{})
}

func TestFirefoxPendingProfile(t *testing.T) {
	b := fixtureFirefox(t)
	if !b.action("register").Registered {
		t.Fatal("fixture registration")
	}
	first := b.retainAck("on.on")
	if first == nil {
		t.Fatal("no marker")
	}
	defer first()
	second := b.retainAck("pending")
	if second == nil {
		t.Fatal("no pending marker")
	}
	status := b.action("status")
	second()
	if !status.Registered || !status.Mixed || status.Connected || status.State != "" || status.Claude != "" {
		t.Fatal("another profile inherited a confirmation", status)
	}
	if got := b.action("status"); !got.Connected || got.Mixed || got.State != "on" || got.Claude != "on" {
		t.Fatal(got)
	}
}

func TestFirefoxMissingHeartbeat(t *testing.T) {
	b := fixtureFirefox(t)
	server, port := net.Pipe()
	defer server.Close()
	defer port.Close()
	if err := port.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.servePort(server, server, func() (firefoxMode, bool) {
			return firefoxMode{Enabled: true}, true
		}, 10*time.Millisecond, 400*time.Millisecond)
	}()
	want := firefoxFrame(`{"enabled":true,"claude":false}`)
	got := make([]byte, len(want))
	read := func() {
		t.Helper()
		if _, err := io.ReadFull(port, got); err != nil || !bytes.Equal(got, want) {
			t.Fatal("missing heartbeat", err)
		}
	}
	read()
	if _, err := port.Write(firefoxFrame(`{"state":"on"}`)); err != nil {
		t.Fatal(err)
	}
	read()
	if got := b.acknowledged(); got != (firefoxAck{State: "on"}) {
		t.Fatal("initial ACK was not visible", got)
	}
	// Leave the second pulse unanswered. The next one must not still
	// advertise the first confirmation, even though the pipe remains open.
	read()
	if got := b.acknowledged(); got != (firefoxAck{}) {
		t.Fatal("stale confirmation", got)
	}
	port.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("host did not stop")
	}
}

func TestFirefoxClockDataMinimization(t *testing.T) {
	const id = "0123456789abcdef"
	for _, val := range []string{"0123456789ABCDEF:site.example", id + ":127.1", id + ":1234.5678"} {
		ack, query := readFirefoxPacket(bytes.NewReader(firefoxFrame(`{"clock":"` + val + `"}`)))
		if ack.State != "" || query != (clockQuery{}) {
			t.Fatal("unexpected clock request")
		}
	}
	// Only the status, allowed endpoint mask and ephemeral comparison
	// token may leave the host. A denied route needs no comparison token.
	report := routes.Report{Status: "blocked", Client: "private", Hosts: "site.example", Target: "private"}
	reply := firefoxClockReply(id, report)
	if reply != (clockReply{id, "blocked", 0, "0"}) {
		t.Fatal("unexpected blocked clock reply")
	}
	var wire bytes.Buffer
	if writeFirefoxFrame(&wire, reply) != nil || !bytes.Equal(wire.Bytes(), firefoxFrame(`{"clock":"0123456789abcdef","status":"blocked","mask":0,"stamp":"0"}`)) {
		t.Fatal("unexpected clock data")
	}
}

func TestFirefoxPauseAndReregistration(t *testing.T) {
	b := fixtureFirefox(t)
	if got := b.action("register"); !got.Registered {
		t.Fatal(got)
	}
	generation := b.generation
	meta, err := os.Stat(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	retain := func(pair string) func() {
		t.Helper()
		release := b.retainAck(pair)
		if release == nil {
			t.Fatal("missing connection marker")
		}
		t.Cleanup(release)
		return release
	}
	// Pausing the shield keeps the extension connected and reports both
	// features as off. Repeating registration is a no-op while current.
	retain("off.off")
	paused := firefoxStatus{Registered: true, Connected: true, State: "off", Claude: "off"}
	for _, action := range []string{"status", "register"} {
		if got := b.action(action); got != paused || b.generation != generation {
			t.Fatal(got)
		}
	}
	if got := b.action("remove"); got != (firefoxStatus{}) || b.current() {
		t.Fatal(got)
	}
	if got := b.action("register"); got != (firefoxStatus{Registered: true}) {
		t.Fatal("reused old ACK", got)
	}
	if err := os.Chtimes(b.manifest, meta.ModTime(), meta.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := b.action("status"); got.Connected || !got.Registered || b.generation == generation {
		t.Fatal("stale generation", got)
	}
	// A legacy state-only reply cannot confirm the optional second layer.
	retain("off")
	if got := b.action("status"); !got.Connected || got.State != "off" || got.Claude != "" {
		t.Fatal(got)
	}
	retain("off.on")
	if got := b.action("status"); !got.Connected || got.State != "off" || got.Claude != "blocked" || !got.Mixed {
		t.Fatal(got)
	}
}
