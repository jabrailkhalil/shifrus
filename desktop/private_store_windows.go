package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

const privateReadFlags = 0

func privateLocal(path string) bool {
	return len(filepath.VolumeName(path)) == 2 && !strings.Contains(path[2:], ":")
}
func privateLinked(info os.FileInfo) bool {
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// Unix owner and mode bits are unavailable on Windows. The file receives
// its own protected DACL at creation, independent of inherited permissions.
func privateOwner(os.FileInfo) bool { return true }
func privateSingle(f *os.File, info os.FileInfo) bool {
	var st syscall.ByHandleFileInformation
	return info.Mode().IsRegular() && !privateLinked(info) && syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &st) == nil && st.NumberOfLinks == 1
}

var privateDescriptor = browser.SystemDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")

func privateCreate(root *os.Root, name string) (*os.File, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return nil, err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid, err := user.User.Sid.String()
	if err != nil {
		return nil, err
	}
	sddl, err := syscall.UTF16PtrFromString("D:P(A;;FA;;;" + sid + ")")
	if err != nil {
		return nil, err
	}
	var sa syscall.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	ok, _, err := privateDescriptor.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&sa.SecurityDescriptor)), 0)
	if ok == 0 {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(sa.SecurityDescriptor))
	path := filepath.Join(root.Name(), name)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ, &sa, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}
