package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func macFixture(t *testing.T) []*macLink {
	t.Helper()
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "Library"), 0700); err != nil {
		t.Fatal(err)
	}
	return macLinks(home, filepath.Join(home, "Shifrus Test.app", "Contents", "MacOS", "shifrus"))
}
func TestMacRegistration(t *testing.T) {
	links := macFixture(t)
	for i, b := range links {
		spec := macFamilies[i]
		want := filepath.Join(b.base, []string{"Mozilla", "Google/Chrome", "Microsoft Edge"}[i], "NativeMessagingHosts", "dev.clickn.shifrus.json")
		if b.manifest != want || b.action("status").Registered {
			t.Fatal(b.manifest)
		}
		if _, e := os.Stat(want); !os.IsNotExist(e) {
			t.Fatal("status created manifest")
		}
		if !b.action("register").Registered || !b.action("register").Registered {
			t.Fatal("register", b.family)
		}
		data, err := os.ReadFile(want)
		var m struct {
			Path, Type, Name string
			Extensions       []string `json:"allowed_extensions"`
			Origins          []string `json:"allowed_origins"`
		}
		if err != nil || json.Unmarshal(data, &m) != nil || m.Path != b.exe || m.Name != firefoxHostName || m.Type != "stdio" {
			t.Fatal("manifest")
		}
		args := []string{chromiumOrigin()}
		if i == 0 {
			if len(m.Extensions) != 1 || m.Extensions[0] != firefoxExtension || m.Origins != nil {
				t.Fatal("wrong Firefox client")
			}
			args = []string{b.manifest, firefoxExtension}
		} else if len(m.Origins) != 1 || m.Origins[0] != chromiumOrigin() || m.Extensions != nil {
			t.Fatal("wrong Chromium client")
		}
		if macCaller(links, spec.binary, args) != i || macCaller(links, spec.binary, append(args, "extra")) != -1 || macCaller(links, "other", args) != -1 {
			t.Fatal("caller")
		}
		args[len(args)-1] = "other"
		if macCaller(links, spec.binary, args) != -1 {
			t.Fatal("unexpected origin")
		}
		b.exe += "-moved"
		if !b.action("status").Stale || !b.action("register").Registered {
			t.Fatal("move")
		}
		if b.action("remove").Error != "" || b.action("status").Registered {
			t.Fatal("unregister")
		}
		if e := os.WriteFile(want, append(data, ' '), 0600); e != nil {
			t.Fatal(e)
		}
		for _, a := range []string{"status", "register", "remove"} {
			if b.action(a).Error != "conflict" {
				t.Fatal("foreign manifest", a)
			}
		}
		if v, _ := os.ReadFile(want); !bytes.Equal(v, append(data, ' ')) {
			t.Fatal("overwrote foreign file")
		}
	}
}
func TestMacRejectRedirect(t *testing.T) {
	b := macFixture(t)[1]
	if e := os.MkdirAll(b.base, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(t.TempDir(), filepath.Join(b.base, "Google")); e != nil {
		t.Skip(e)
	}
	if b.action("register").Error != "conflict" {
		t.Fatal("accepted symlink")
	}
}

func TestMacBridgeAPI(t *testing.T) {
	b := macFixture(t)[2]
	for _, body := range []string{`{"action":"register","path":"other"}`, `{"action":"register","action":"status"}`, `{"action":"register"}`} {
		r := httptest.NewRequest("POST", "http://local/api/edge", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://local")
		if strings.Count(body, ":") == 1 {
			r.Header.Set("Origin", "http://untrusted")
		}
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		if w.Code < 400 || b.action("status").Registered {
			t.Fatal("unexpected registration")
		}
	}
}

func nativePacket(t *testing.T, c net.Conn, v any) {
	t.Helper()
	var n uint32
	if e := binary.Read(c, binary.LittleEndian, &n); e != nil || n == 0 || n > 512 {
		t.Fatal("no frame", e, n)
	}
	payload := make([]byte, n)
	if _, e := io.ReadFull(c, payload); e != nil || json.Unmarshal(payload, v) != nil {
		t.Fatal("bad frame", e)
	}
}
func waitMac(t *testing.T, b *macLink, want string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		st := b.action("status")
		if st.State == want && st.Connected == (want != "") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("wrong link state", b.action("status"))
}
func TestMacLiveProfiles(t *testing.T) {
	b := macFixture(t)[1]
	if !b.action("register").Registered {
		t.Fatal("register")
	}
	open := func(state string) net.Conn {
		client, server := net.Pipe()
		t.Cleanup(func() { client.Close() })
		client.SetDeadline(time.Now().Add(5 * time.Second))
		go func() { defer server.Close(); b.session(server, 10*time.Millisecond, time.Second) }()
		var mode firefoxMode
		nativePacket(t, client, &mode)
		if !mode.Enabled || !mode.Claude {
			t.Fatal(mode)
		}
		if e := writeFirefoxFrame(client, map[string]string{"state": state, "claude": "on"}); e != nil {
			t.Fatal(e)
		}
		return client
	}
	one := open("on")
	waitMac(t, b, "on")
	two := open("blocked")
	waitMac(t, b, "blocked")
	if b.action("status").Claude != "on" {
		t.Fatal("crossed acknowledgements")
	}
	two.Close()
	waitMac(t, b, "on")
	if err := writeFirefoxFrame(one, map[string]string{"clock": "0123456789abcdef:example.org"}); err != nil {
		t.Fatal(err)
	}
	var reply clockReply
	nativePacket(t, one, &reply)
	if reply.Clock != "0123456789abcdef" || reply.Status == "" {
		t.Fatal(reply)
	}
	if b.action("remove").Error != "" || !b.action("register").Registered {
		t.Fatal("replace")
	}
	var mode firefoxMode
	nativePacket(t, one, &mode)
	if mode.Enabled || mode.Claude || !mode.Removed {
		t.Fatal("old session active")
	}
	_ = writeFirefoxFrame(one, map[string]string{"state": "off", "claude": "off"})
	waitMac(t, b, "")
}

func TestMacSocketRelay(t *testing.T) {
	links := macFixture(t)
	// A short address also exercises Darwin's sockaddr_un limit on macOS.
	dir, err := os.MkdirTemp("", "sf")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	listener, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go macServe(listener, links)
	for i, b := range links {
		if !b.action("register").Registered {
			t.Fatal("register")
		}
		c, e := net.Dial("unix", listener.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		browser, host := net.Pipe()
		done := make(chan error, 1)
		go func() { defer c.Close(); defer host.Close(); done <- macRelay(c, i, host, host) }()
		browser.SetDeadline(time.Now().Add(4 * time.Second))
		var mode firefoxMode
		nativePacket(t, browser, &mode)
		if !mode.Enabled || !mode.Claude {
			t.Fatal("empty shield")
		}
		if e := writeFirefoxFrame(browser, map[string]string{"state": "on", "claude": "on"}); e != nil {
			t.Fatal(e)
		}
		waitMac(t, b, "on")
		browser.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("stuck relay")
		}
		waitMac(t, b, "")
	}
}

func TestMacOrderlyQuit(t *testing.T) {
	links := macFixture(t)
	b := links[0]
	if !b.action("register").Registered {
		t.Fatal("register")
	}
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(4 * time.Second))
	go func() { defer server.Close(); b.session(server, 10*time.Millisecond, time.Second) }()
	var first, last firefoxMode
	nativePacket(t, client, &first)
	if !first.Enabled || writeFirefoxFrame(client, map[string]string{"state": "on", "claude": "on"}) != nil {
		t.Fatal("connect")
	}
	waitMac(t, b, "on")
	finished := make(chan struct{})
	go func() { stopMacLinks(links); close(finished) }()
	nativePacket(t, client, &last)
	if !last.Quit || last.Enabled || last.Claude || last.Removed {
		t.Fatal(last)
	}
	if e := writeFirefoxFrame(client, map[string]string{"state": "off", "claude": "off"}); e != nil {
		t.Fatal(e)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled")
	}
	if state := b.action("status"); !state.Registered || state.Connected {
		t.Fatal(state)
	}
}
