package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"
)

// Exercise the actual Windows API without changing any Windows preference.
// Only create a unique volatile test key. Never open an existing key for writes.
func volatileTestKey(t *testing.T) string {
	t.Helper()
	id, err := generateSecretHex(16)
	if err != nil {
		t.Fatal(err)
	}
	path := `Software\ShifrusTest-` + id
	keyName, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var key syscall.Handle
	var disposition uint32
	create := registryLib.NewProc("RegCreateKeyExW")
	code, _, _ := create.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(keyName)), 0, 0,
		1, // REG_OPTION_VOLATILE
		syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&disposition)))
	if code != 0 {
		t.Fatal(syscall.Errno(code))
	}
	syscall.RegCloseKey(key)
	if disposition != 1 {
		t.Fatal("expected a fresh test key")
	}
	t.Cleanup(func() {
		code, _, _ := registryLib.NewProc("RegDeleteKeyW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(keyName)))
		if code != 0 {
			t.Errorf("remove test key: %v", syscall.Errno(code))
		}
	})
	return path
}

func TestVolatileRegistryRoundTrip(t *testing.T) {
	path := volatileTestKey(t)
	var err error
	pref := settingSpec{path: path, name: "Fixture"}
	st := registrySettings{}
	check := func(expected int) {
		t.Helper()
		if got, err := st.read(pref); err != nil || got != expected {
			t.Fatalf("got %d, want %d, err=%v", got, expected, err)
		}
	}
	check(absentValue)
	if err = st.replace(pref, absentValue, 1); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err = st.replace(pref, 0, absentValue); !errors.Is(err, errMismatch) {
		t.Fatal("expected stale state refusal")
	}
	check(1)
	if err = st.replace(pref, 1, 0); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err = st.replace(pref, 0, absentValue); err != nil {
		t.Fatal(err)
	}
	check(absentValue)
}

// Route every registry operation to a newly created, volatile key and all
// hosts operations to a regular temporary file. No real elevation required.
type temporaryStore struct{ path string }

func (s temporaryStore) read(spec settingSpec) (int, error) {
	spec.path = s.path
	return registrySettings{}.read(spec)
}
func (s temporaryStore) replace(spec settingSpec, from, to int) error {
	spec.path = s.path
	return registrySettings{}.replace(spec, from, to)
}
func (temporaryStore) managed(settingSpec) (bool, error) { return false, nil }

func TestBasicOnWindows(t *testing.T) {
	store := temporaryStore{volatileTestKey(t)}
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := []byte("# test only\r\n192.0.2.3 " + shieldRules[0].Host + "\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	c := &controls{store: store, historyFile: filepath.Join(dir, "history.json")}
	s := &shieldService{
		controls: c,
		read: func() (shieldFile, error) {
			data, err := os.ReadFile(path)
			if err != nil {
				return shieldFile{}, err
			}
			return shieldParse(data)
		},
		apply: func(revision, mask string) error { return rewriteHosts(path, revision, mask) },
	}
	b := &basicProtection{c, s}
	before := stepBasic(b, "status", basicView{})
	if before.Domains != len(shieldRules)-1 || before.CanUndo {
		t.Fatal(before)
	}
	after := stepBasic(b, "apply", before)
	if after.Error != "" || after.CanApply || !after.CanUndo {
		t.Fatal(after)
	}
	for _, setting := range preferences {
		if got, err := store.read(setting); err != nil || got != setting.limited {
			t.Fatal(setting.id, got, err)
		}
	}
	restored := stepBasic(b, "undo", after)
	if restored.Error != "" || restored.CanUndo || restored.Revision != before.Revision {
		t.Fatal(restored)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatal("hosts did not round-trip")
	}
	// Verify both switch modes and the editor on Windows plumbing as well.
	saved := editFilter(t, b, shieldRequest{"save", restored.Revision, []string{shieldRules[1].Host}}, 200)
	if len(saved.Active) != 0 || len(saved.Selected) != 1 {
		t.Fatal(saved.Error)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatal("saving rules while off rewrote hosts")
	}
	pinned := stepBasic(b, "always", basicView{Revision: saved.BasicRevision})
	if !pinned.AlwaysOn || pinned.Enabled || pinned.Domains != 1 || pinned.Error != "" {
		t.Fatal(pinned)
	}
	on := stepBasic(b, "apply", pinned)
	disabled := stepBasic(b, "undo", on)
	if !disabled.AlwaysOn || disabled.Enabled || disabled.Domains != 1 || disabled.Error != "" {
		t.Fatal(disabled)
	}
	for _, setting := range preferences {
		if got, err := store.read(setting); err != nil || got != absentValue {
			t.Fatal(setting.id, got, err)
		}
	}
	if view := readFilter(t, b); len(view.Active) != 1 || view.Active[0] != shieldRules[1].Host {
		t.Fatal("independent selection missing")
	}
	if unpinned := stepBasic(b, "linked", disabled); unpinned.Error != "" || unpinned.AlwaysOn || unpinned.Enabled {
		t.Fatal(unpinned)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatal("returning to linked mode did not restore original hosts")
	}
}

func TestConfigureWindowsAndFirefoxFollowTheSameSwitch(t *testing.T) {
	b, fixture := fixtureBasic(t)
	store := temporaryStore{volatileTestKey(t)}
	b.controls.store = store
	check := func(v basicView, wantBrowser bool, protected ...string) {
		t.Helper()
		if v.Error != "" || v.Partial || fixture.prompts != 0 {
			t.Fatal(v)
		}
		h, err := b.controls.load()
		// Avoid probing the system hosts even via the migration path.
		if err != nil || h.Mode == "" || firefoxProtectionMode(h).Enabled != wantBrowser {
			t.Fatal("unexpected browser setting", err)
		}
		for _, spec := range preferences {
			want := absentValue
			for _, id := range protected {
				if spec.id == id {
					want = spec.limited
				}
			}
			if got, err := store.read(spec); err != nil || got != want {
				t.Fatal(spec.id, got, err)
			}
		}
	}
	start := readFilter(t, b)
	empty := editFilter(t, b, shieldRequest{"save", start.Revision, []string{}}, 200)
	off := configure(b, basicView{Revision: empty.BasicRevision}, "usage", "language")
	check(off, false)
	on := stepBasic(b, "apply", off)
	check(on, true, "ads", "offers")
	changed := configure(b, on, "ads", "browser")
	check(changed, false, "offers", "language", "usage")
	included := configure(b, changed)
	check(included, true, "ads", "offers", "language", "usage")
	check(stepBasic(b, "undo", included), false)
}
