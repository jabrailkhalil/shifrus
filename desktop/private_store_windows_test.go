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
	for _, step := range []string{"create", "replace"} {
		t.Run(step, func(t *testing.T) {
			if err := writePrivateFile(path, []byte(step)); err != nil {
				t.Fatal(err)
			}
			requirePrivateDACL(t, path, user.User.Sid)
			if data, err := readPrivateFile(path, len(step)); err != nil || string(data) != step {
				t.Fatal("private file did not contain the new value", err)
			}
		})
	}
}

// SDDL can abbreviate the current SID (for example as LA). Compare the
// descriptor, ACE and SID themselves, regardless of textual representation.
func requirePrivateDACL(t *testing.T, path string, user *syscall.SID) {
	t.Helper()
	const (
		fileObject              = 1
		daclSecurityInformation = 4
		daclPresent             = 0x0004
		daclProtected           = 0x1000
		aclSizeInformation      = 2
		accessAllowedACE        = 0
		fileAllAccess           = 0x001f01ff
	)
	api := browser.SystemDLL("advapi32.dll")
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// Both the ACL and the ACE below point into the returned descriptor.
	var sd, acl uintptr
	rc, _, _ := api.NewProc("GetNamedSecurityInfoW").Call(uintptr(unsafe.Pointer(name)), fileObject, daclSecurityInformation,
		0, 0, uintptr(unsafe.Pointer(&acl)), 0, uintptr(unsafe.Pointer(&sd)))
	if rc != 0 {
		t.Fatal("GetNamedSecurityInfoW", syscall.Errno(rc))
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	var control uint16
	var revision uint32
	ok, _, err := api.NewProc("GetSecurityDescriptorControl").Call(sd, uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&revision)))
	if ok == 0 {
		t.Fatal("GetSecurityDescriptorControl", err)
	}
	if control&daclPresent == 0 || control&daclProtected == 0 || acl == 0 {
		t.Fatalf("expected a protected, non-null DACL, control=%#x null=%t", control, acl == 0)
	}
	var info struct {
		aceCount, bytesUsed, bytesFree uint32
	}
	ok, _, err = api.NewProc("GetAclInformation").Call(acl, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), aclSizeInformation)
	if ok == 0 {
		t.Fatal("GetAclInformation", err)
	}
	if info.aceCount != 1 {
		t.Fatalf("expected exactly one ACE, got %d", info.aceCount)
	}
	var ace *struct {
		kind, flags uint8
		size        uint16
		mask        uint32
		sidStart    uint32
	}
	ok, _, err = api.NewProc("GetAce").Call(acl, 0, uintptr(unsafe.Pointer(&ace)))
	if ok == 0 || ace == nil {
		t.Fatal("GetAce", err)
	}
	if ace.kind != accessAllowedACE || ace.flags != 0 || ace.mask != fileAllAccess {
		t.Fatalf("expected explicit full file access, type=%d flags=%#x mask=%#x", ace.kind, ace.flags, ace.mask)
	}
	if int(ace.size) != int(unsafe.Offsetof(ace.sidStart))+user.Len() {
		t.Fatalf("unexpected access ACE size %d", ace.size)
	}
	equal, _, _ := api.NewProc("EqualSid").Call(uintptr(unsafe.Pointer(&ace.sidStart)), uintptr(unsafe.Pointer(user)))
	if equal == 0 {
		t.Fatal("the sole ACE does not grant access to the current process user")
	}
}
