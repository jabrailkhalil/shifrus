package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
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
