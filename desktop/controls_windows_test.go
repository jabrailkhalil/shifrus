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
}
