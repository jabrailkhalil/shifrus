package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"shifrus/internal/browser"
)

func firefoxProcessFixture(dir string) *firefoxBridge {
	b := macFirefoxBridge(dir, filepath.Join(dir, "Shifrus.app", "Contents", "MacOS", "shifrus"))
	b.generation = 1
	return b
}

func fixtureFirefox(t *testing.T) *firefoxBridge {
	t.Helper()
	b := firefoxProcessFixture(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(b.exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.exe, []byte("test only, never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFirefoxPerUserRegistration(t *testing.T) {
	b := fixtureFirefox(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := filepath.Join(home, "Library", "Application Support", "Mozilla", "NativeMessagingHosts", "dev.clickn.shifrus.json")
	if got := newFirefoxBridge().manifest; got != want {
		t.Fatalf("wrong native host path %q", got)
	}
	if got := b.action("status"); got != (firefoxStatus{}) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Dir(b.manifest)); !os.IsNotExist(err) {
		t.Fatal("status wrote files")
	}
	for i := 0; i < 2; i++ {
		if got := b.action("register"); got != (firefoxStatus{Registered: true}) {
			t.Fatal(got)
		}
	}
	data, err := os.ReadFile(b.manifest)
	if err != nil {
		t.Fatal(err)
	}
	var m firefoxManifest
	if json.Unmarshal(data, &m) != nil || m.Name != firefoxHostName || m.Path != b.exe || m.Type != "stdio" || !slices.Equal(m.Allowed, []string{firefoxExtension}) {
		t.Fatalf("unrecognized manifest %s", data)
	}
	if info, e := os.Stat(b.manifest); e != nil || info.Mode().Perm() != 0600 {
		t.Fatal("manifest is not private")
	}
	next := filepath.Join(filepath.Dir(b.exe), "Новая версия")
	if err := os.Rename(b.exe, next); err != nil {
		t.Fatal(err)
	}
	b.exe = next
	if got := b.action("status"); !got.Stale || got.Registered {
		t.Fatal(got)
	}
	if got := b.action("register"); got.Stale || !got.Registered || !b.current() {
		t.Fatal(got)
	}
	for i := 0; i < 2; i++ {
		if got := b.action("remove"); got != (firefoxStatus{}) {
			t.Fatal(got)
		}
	}
	if _, err := os.Stat(b.manifest); !os.IsNotExist(err) {
		t.Fatal("leftover manifest")
	}
}

func TestFirefoxRefuseChangedOrLinkedManifest(t *testing.T) {
	for _, kind := range []string{"foreign", "extra", "symlink", "hardlink", "directory", "parent", "writable"} {
		t.Run(kind, func(t *testing.T) {
			b := fixtureFirefox(t)
			parent := filepath.Dir(b.manifest)
			if err := os.MkdirAll(parent, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "foreign.json")
			data := firefoxBytes(b.exe)
			if err := os.WriteFile(target, data, 0600); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "foreign":
				err = os.WriteFile(b.manifest, bytes.Replace(data, []byte(firefoxExtension), []byte("unknown@example.org"), 1), 0600)
			case "extra":
				err = os.WriteFile(b.manifest, append(data, ' '), 0600)
			case "symlink":
				err = os.Symlink(target, b.manifest)
			case "hardlink":
				err = os.Link(target, b.manifest)
			case "directory":
				err = os.Mkdir(b.manifest, 0700)
			case "parent":
				if e := os.Remove(parent); e != nil {
					t.Fatal(e)
				}
				err = os.Symlink(filepath.Dir(target), parent)
			case "writable":
				if e := os.WriteFile(b.manifest, data, 0600); e != nil {
					t.Fatal(e)
				}
				err = os.Chmod(b.manifest, 0666)
			}
			if err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(b.manifest)
			for _, action := range []string{"status", "register", "remove"} {
				if got := b.action(action); got.Error != "conflict" || got.Registered {
					t.Fatal(got)
				}
			}
			after, _ := os.ReadFile(b.manifest)
			actual, e := os.ReadFile(target)
			if !bytes.Equal(before, after) || e != nil || !bytes.Equal(actual, data) {
				t.Fatal("foreign content changed")
			}
		})
	}
}

func TestFirefoxMacAcknowledgements(t *testing.T) {
	b := fixtureFirefox(t)
	if got := b.action("register"); !got.Registered {
		t.Fatal(got)
	}
	retain := func(pair string) func() {
		t.Helper()
		release := b.retainAck(pair)
		if release == nil {
			t.Fatal("no marker")
		}
		t.Cleanup(release)
		return release
	}
	first, second := retain("on.on"), retain("on.on")
	if got := b.acknowledged(); got != (firefoxAck{"on", "on"}) {
		t.Fatal(got)
	}
	first()
	third := retain("on.off")
	if got := b.acknowledged(); got != (firefoxAck{"on", "blocked"}) {
		t.Fatal(got)
	}
	second()
	if got := b.acknowledged(); got != (firefoxAck{"on", "off"}) {
		t.Fatal(got)
	}
	old := time.Now().Add(-4 * firefoxPulse)
	if err := os.Chtimes(b.lockName("on.off"), old, old); err != nil {
		t.Fatal(err)
	}
	if got := b.acknowledged(); got != (firefoxAck{}) {
		t.Fatal("expired marker", got)
	}
	third()
	if entries, e := os.ReadDir(b.locks); e != nil || len(entries) != 0 {
		t.Fatal("leftover locks", entries, e)
	}
}

func TestFirefoxMacSessionScope(t *testing.T) {
	b := fixtureFirefox(t)
	if b.sessionOpen() {
		t.Fatal("unexpected session")
	}
	stop := b.beginSession()
	defer stop()
	if !b.sessionOpen() {
		t.Fatal("missing session")
	}
	other := fixtureFirefox(t)
	if other.sessionOpen() {
		t.Fatal("wrong session visible")
	}
	stop()
	if b.sessionOpen() {
		t.Fatal("expired session still active")
	}
}

func TestFirefoxMacSetupCandidates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, "Applications", "Firefox.app", "Contents", "MacOS", "firefox")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test"), 0700); err != nil {
		t.Fatal(err)
	}
	candidate := browser.Browser{ID: "firefox", Path: path}
	if setupBrowser(candidate) {
		t.Fatal("accepted a directory without a valid bundle manifest")
	}
	plist := []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
    <key>CFBundleExecutable</key><string>firefox</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleIdentifier</key><string>org.mozilla.firefox</string>
    </dict></plist>`)
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "Info.plist"), plist, 0600); err != nil {
		t.Fatal(err)
	}
	if !setupBrowser(candidate) {
		t.Fatal("missing installed Firefox")
	}
	candidate.Custom = true
	if setupBrowser(candidate) {
		t.Fatal("accepted custom executable")
	}
	for _, path := range []string{"firefox", "/Applications/firefox", "/Applications/Firefox.app/Contents/MacOS/firefox-helper", "/tmp/../Firefox.app/Contents/MacOS/firefox"} {
		if isFirefoxProcess(path) {
			t.Fatal("unexpected parent", path)
		}
	}
}
