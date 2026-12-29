package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"

	"shifrus/internal/browser"
)

func TestPrivateStoreWindowsACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private.json")
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := user.User.Sid.String()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"initial", "replacement"} {
		if err := writePrivateFile(path, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	api := browser.SystemDLL("advapi32.dll")
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	const dacl = 4
	var sd uintptr
	rc, _, _ := api.NewProc("GetNamedSecurityInfoW").Call(uintptr(unsafe.Pointer(name)), 1, dacl, 0, 0, 0, 0, uintptr(unsafe.Pointer(&sd)))
	if rc != 0 {
		t.Fatal(syscall.Errno(rc))
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	var text *uint16
	var size uint32
	ok, _, err := api.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW").Call(sd, 1, dacl, uintptr(unsafe.Pointer(&text)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		t.Fatal(err)
	}
	defer syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(text))))
	if got := syscall.UTF16ToString(unsafe.Slice(text, size)); got != "D:P(A;;FA;;;"+sid+")" {
		t.Fatal("unexpected access permissions")
	}
}
