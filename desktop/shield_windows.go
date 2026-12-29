package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

// Always use the actual OS directory. Do not follow a user-provided path,
// a link, a hardlink or an alternate file used by a different hosts manager.
func systemHosts() string {
	return filepath.Join(filepath.Dir(kernelAPI.Name), "drivers", "etc", "hosts")
}

func openHosts(path string) (*os.File, []byte, error) {
	return accessHosts(path, false)
}

func accessHosts(path string, editing bool) (*os.File, []byte, error) {
	if !unredirected(path) {
		return nil, nil, errDenied
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, errDenied
	}
	access := uint32(syscall.GENERIC_READ)
	if editing {
		access |= syscall.GENERIC_WRITE
	}
	// Exclude other writers and renames while comparing and modifying the file.
	h, err := syscall.CreateFile(p, access, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, nil, errDenied
	}
	var st syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(h, &st) != nil || st.NumberOfLinks != 1 || st.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		syscall.CloseHandle(h)
		return nil, nil, errDenied
	}
	f := os.NewFile(uintptr(h), path)
	b, err := io.ReadAll(io.LimitReader(f, shieldMax+1))
	if err != nil || len(b) > shieldMax {
		f.Close()
		return nil, nil, errFormat
	}
	return f, b, nil
}

// Run only this EXE's narrow command on UAC approval. Never run the HTTP
// server elevated on behalf of an unelevated panel.
type shieldShellInfo struct {
	size, mask            uint32
	owner                 uintptr
	verb, file, args, dir *uint16
	show                  int32
	instance, list        uintptr
	class                 *uint16
	key                   uintptr
	hotkey                uint32
	icon, process         uintptr
}

func requestSystemShield(revision, mask string) error {
	args := []string{revision, mask}
	if !validShieldCommand(args) {
		return errChoice
	}
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return errDenied
	}
	defer token.Close()
	var elevated, n uint32
	if syscall.GetTokenInformation(token, 20, (*byte)(unsafe.Pointer(&elevated)), 4, &n) != nil || n != 4 {
		return errDenied
	}
	if elevated != 0 {
		return rewriteHosts(systemHosts(), revision, mask)
	}
	exe, err := os.Executable()
	if err != nil || !unredirected(exe) {
		return errElevation
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	target, _ := syscall.UTF16PtrFromString(exe)
	params, _ := syscall.UTF16PtrFromString("--tracking-filter " + strings.Join(args, " "))
	dir, _ := syscall.UTF16PtrFromString(filepath.Dir(kernelAPI.Name))
	request := shieldShellInfo{mask: 0x40 | 0x100 | 0x400, verb: verb, file: target, args: params, dir: dir}
	request.size = uint32(unsafe.Sizeof(request))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ok, _, err := browser.SystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&request)))
	if ok == 0 || request.process == 0 {
		if errors.Is(err, syscall.Errno(1223)) {
			return errElevation
		}
		return errDenied
	}
	h := syscall.Handle(request.process)
	defer syscall.CloseHandle(h)
	result, err := syscall.WaitForSingleObject(h, 30000)
	var code uint32
	if err != nil || result != syscall.WAIT_OBJECT_0 || syscall.GetExitCodeProcess(h, &code) != nil || code >= uint32(len(shieldExit)) {
		return errVerification
	}
	return shieldExit[code]
}
