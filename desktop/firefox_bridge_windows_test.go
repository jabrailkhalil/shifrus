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
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Exercise actual registry semantics in a private application hive, not
// HKEY_CURRENT_USER, and ensure the key disappears without touching siblings.
func fixtureFirefox(t *testing.T) *firefoxBridge {
	t.Helper()
	dir := t.TempDir()
	file := syscall.StringToUTF16Ptr(filepath.Join(dir, "firefox.hive"))
	var root syscall.Handle
	code, _, _ := registryLib.NewProc("RegLoadAppKeyW").Call(uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(&root)), syscall.KEY_ALL_ACCESS, 1, 0)
	if code != 0 {
		t.Fatal(syscall.Errno(code))
	}
	t.Cleanup(func() { syscall.RegCloseKey(root) })
	return &firefoxBridge{root: root, manifest: filepath.Join(dir, "Shifrus", "firefox", firefoxHostName+".json"), exe: filepath.Join(dir, "Сборка 1", "Shifrus.exe")}
}

func TestFirefoxPrivateHive(t *testing.T) {
	b := fixtureFirefox(t)
	if status := b.action("status"); status != (firefoxStatus{}) {
		t.Fatal(status)
	}
	if _, err := os.Stat(b.manifest); !os.IsNotExist(err) {
		t.Fatal("status wrote manifest")
	}
	for i := 0; i < 2; i++ {
		if r := b.action("register"); r != (firefoxStatus{Registered: true}) {
			t.Fatal(r)
		}
	}
	data, err := os.ReadFile(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	var m firefoxManifest
	if json.Unmarshal(data, &m) != nil || m.Path != b.exe || m.Type != "stdio" || m.Name != firefoxHostName || len(m.Allowed) != 1 || m.Allowed[0] != firefoxExtension {
		t.Fatal("unexpected manifest")
	}
	b.exe = filepath.Join(filepath.Dir(b.exe), "Новая версия.exe")
	if r := b.action("status"); r.Registered || !r.Stale || r.Error != "" {
		t.Fatal(r)
	}
	if r := b.action("register"); !r.Registered || r.Stale || r.Error != "" || !b.current() {
		t.Fatal(r)
	}
	if current, err := b.owner(); err != nil || current != b.exe {
		t.Fatal(current, err)
	}
	for i := 0; i < 2; i++ {
		if r := b.action("remove"); r != (firefoxStatus{}) {
			t.Fatal(r)
		}
	}
	if keyed, e := b.registeredKey(); keyed || e != nil {
		t.Fatal("leftover registration")
	}
	if _, err := os.Stat(b.manifest); !os.IsNotExist(err) {
		t.Fatal("leftover manifest")
	}
}

func TestFirefoxForeignRegistration(t *testing.T) {
	b := fixtureFirefox(t)
	other := &firefoxBridge{root: b.root, manifest: filepath.Join(filepath.Dir(b.manifest), "other.json"), exe: b.exe}
	if r := other.action("register"); !r.Registered {
		t.Fatal(r)
	}
	for _, action := range []string{"status", "remove", "register"} {
		if b.action(action).Error != "conflict" || !other.current() {
			t.Fatal(action, "foreign key modified")
		}
	}
	other.action("remove")
	if r := b.action("register"); !r.Registered {
		t.Fatal(r)
	}
	data := bytes.Replace(firefoxBytes(b.exe), []byte(firefoxExtension), []byte("unknown@example.org"), 1)
	if err := os.WriteFile(b.manifest, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"register", "remove"} {
		if b.action(action).Error != "conflict" {
			t.Fatal(action, "unexpected file accepted")
		}
		current, e := os.ReadFile(b.manifest)
		if e != nil || !bytes.Equal(current, data) {
			t.Fatal("foreign file modified")
		}
	}
}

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

func TestFirefoxAcknowledgements(t *testing.T) {
	b := fixtureFirefox(t)
	a, both := b.retain("on"), b.retain("on")
	if a == 0 || both == 0 {
		t.Fatal("no local events")
	}
	if b.acknowledged() != (firefoxAck{State: "on"}) {
		t.Fatal("missing on")
	}
	syscall.CloseHandle(a)
	if b.acknowledged() != (firefoxAck{State: "on"}) {
		t.Fatal("one remaining host")
	}
	off := b.retain("off")
	if b.acknowledged() != (firefoxAck{State: "blocked"}) {
		t.Fatal("mixed replies")
	}
	syscall.CloseHandle(both)
	if b.acknowledged() != (firefoxAck{State: "off"}) {
		t.Fatal("one host")
	}
	syscall.CloseHandle(off)
	if b.acknowledged() != (firefoxAck{}) {
		t.Fatal("stale connections")
	}
}

func TestFirefoxPairAcknowledgement(t *testing.T) {
	b := fixtureFirefox(t)
	if !b.action("register").Registered {
		t.Fatal("registration")
	}
	check := func(cookie, claude string) {
		t.Helper()
		if got := b.action("status"); !got.Connected || !got.Registered || got.State != cookie || got.Claude != claude {
			t.Fatal(got, cookie, claude)
		}
	}
	add := func(name string) func() {
		t.Helper()
		h := b.retain(name)
		if h == 0 {
			t.Fatal("no marker")
		}
		return func() { syscall.CloseHandle(h) }
	}
	first := add("on.on")
	check("on", "on")
	second := add("on.off")
	check("on", "blocked")
	second()
	third := add("off.on")
	check("blocked", "on")
	third()
	legacy := add("on")
	check("on", "blocked")
	first()
	check("on", "")
	legacy()
	if got := b.action("status"); got.Connected || got.Claude != "" || got.State != "" {
		t.Fatal(got)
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

func TestChromiumNativeBridge(t *testing.T) {
	ff := fixtureFirefox(t)
	for exe, family := range map[string]string{"chrome.exe": "chrome", "msedge.exe": "edge"} {
		args := []string{chromiumOrigin(), "--parent-window=0"}
		b := nativeCaller(exe, args)
		if b == nil || b.family != family || b.regPath() == firefoxRegPath {
			t.Fatal(family)
		}
		b.root, b.exe, b.manifest = ff.root, ff.exe, filepath.Join(filepath.Dir(filepath.Dir(ff.manifest)), family, "bridge.json")
		if status := b.action("register"); !status.Registered || !b.current() {
			t.Fatal(status)
		}
		if ok, _ := ff.registeredKey(); ok {
			t.Fatal("cross-registration")
		}
		data, err := os.ReadFile(b.manifest)
		if err != nil || !bytes.Contains(data, []byte(`"allowed_origins":["`+chromiumOrigin()+`"]`)) {
			t.Fatal(string(data), err)
		}
		if err = os.WriteFile(b.manifest, bytes.Replace(data, []byte(chromiumOrigin()), []byte("*"), 1), 0600); err != nil {
			t.Fatal(err)
		}
		if b.current() || b.action("remove").Error != "conflict" {
			t.Fatal("foreign manifest accepted")
		}
		if err = os.WriteFile(b.manifest, data, 0600); err != nil {
			t.Fatal(err)
		}
		if status := b.action("remove"); status.Error != "" || b.current() {
			t.Fatal(status)
		}
		for _, bad := range [][]string{{"chrome-extension://other/", args[1]}, {args[0], "--parent-window=-1"}, {args[0]}, {args[0], args[1], "extra"}} {
			if nativeCaller(exe, bad) != nil {
				t.Fatal(bad)
			}
		}
		if nativeCaller("cmd.exe", args) != nil {
			t.Fatal("wrong parent")
		}
	}
}
