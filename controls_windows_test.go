package main

import (
	"errors"
	"syscall"
	"testing"
	"unsafe"
)

// Exercise the actual Windows API without changing any Windows preference.
// Only create a unique volatile test key. Never open an existing key for writes.
func TestVolatileRegistryRoundTrip(t *testing.T) {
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
	defer func() {
		code, _, _ := registryLib.NewProc("RegDeleteKeyW").Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(keyName)))
		if code != 0 {
			t.Errorf("remove test key: %v", syscall.Errno(code))
		}
	}()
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
