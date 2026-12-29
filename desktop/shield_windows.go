package main

import (
	"bytes"
	"encoding/hex"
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

func trackerCount() int {
	f, err := readSystemShield()
	if err != nil {
		return -1
	}
	return len(f.view.Active)
}

func readSystemShield() (shieldFile, error) {
	f, data, err := openHosts(systemHosts())
	if err != nil {
		return shieldFile{}, err
	}
	defer f.Close()
	return shieldParse(data)
}

func fileMatches(path string, expected []byte) bool {
	f, buf, err := openHosts(path)
	if err != nil {
		return false
	}
	f.Close()
	return bytes.Equal(buf, expected)
}

func rewriteHosts(path, revision, mask string) error {
	selected, err := shieldDecode(mask)
	if err != nil {
		return err
	}
	f, original, err := accessHosts(path, true)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode().Perm()&0200 == 0 {
		return errDenied
	}
	if shieldDigest(original) != revision {
		return errConflict
	}
	view, err := shieldParse(original)
	if err != nil {
		return err
	}
	result, err := view.render(selected)
	if err != nil {
		return err
	}
	if bytes.Equal(result, original) {
		return nil
	}
	parsed, err := shieldParse(result)
	if err != nil || !bytes.Equal(parsed.user, view.user) {
		return errVerification
	}
	// ReplaceFileW changes the Windows owner and primary group when an
	// administrator edits a SYSTEM-owned file. Keep the original file object,
	// its ACL, streams and owner. Normal changes only touch our suffix.
	offset := 0
	for offset < len(original) && offset < len(result) && original[offset] == result[offset] {
		offset++
	}
	// Do not start a write if the host file was replaced since opening it.
	latest, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, latest) {
		return errConflict
	}
	return commitShieldTail(f, original, result, offset)
}

type shieldWriter interface {
	io.WriterAt
	io.ReaderAt
	Sync() error
	Truncate(int64) error
	Stat() (os.FileInfo, error)
}

// A write error, short write or failed verification rolls back through the
// same locked handle. Do not truncate before the replacement bytes exist.
func commitShieldTail(f shieldWriter, before, after []byte, offset int) error {
	write := func(data []byte) bool {
		if offset < len(data) {
			n, err := f.WriteAt(data[offset:], int64(offset))
			if err != nil || n != len(data)-offset {
				return false
			}
		}
		if f.Truncate(int64(len(data))) != nil || f.Sync() != nil {
			return false
		}
		info, err := f.Stat()
		if err != nil || info.Size() != int64(len(data)) {
			return false
		}
		buf := make([]byte, len(data))
		n, err := f.ReadAt(buf, 0)
		return (err == nil || err == io.EOF) && n == len(buf) && bytes.Equal(data, buf)
	}
	if write(after) {
		return nil
	}
	if write(before) {
		return errDenied
	}
	return errVerification
}

var shieldExit = []error{nil, errDenied, errConflict, errModified, errFormat, errChoice, errVerification}

func validShieldCommand(args []string) bool {
	if len(args) != 2 || len(args[0]) != 64 {
		return false
	}
	if _, err := hex.DecodeString(args[0]); err != nil {
		return false
	}
	_, err := shieldDecode(args[1])
	return err == nil
}
func applyShieldCommand(args []string) int {
	if !validShieldCommand(args) {
		return 5
	}
	err := rewriteHosts(systemHosts(), args[0], args[1])
	for i, v := range shieldExit {
		if v == err {
			return i
		}
	}
	return 1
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
