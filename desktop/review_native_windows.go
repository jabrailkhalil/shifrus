package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"shifrus/internal/browser"
	"syscall"
	"unsafe"
)

// Windows Credential Manager keeps a remembered personal key in this user's
// local vault. The panel can check for its presence but cannot read it back.
type reviewCredential struct {
	Flags, Kind     uint32
	Target, Comment *uint16
	LastWritten     syscall.Filetime
	Length          uint32
	Blob            *byte
	Persist, Count  uint32
	Attributes      uintptr
	Alias, User     *uint16
}

const vtVaultName = "Shifrus:VirusTotal:API:v1"

func readVTKey(targetName string) (string, error) {
	target := syscall.StringToUTF16Ptr(targetName)
	var c *reviewCredential
	ok, _, err := registryLib.NewProc("CredReadW").Call(uintptr(unsafe.Pointer(target)), 1, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 {
		return "", err
	}
	defer registryLib.NewProc("CredFree").Call(uintptr(unsafe.Pointer(c)))
	if c == nil || c.Length != 64 || c.Blob == nil {
		return "", os.ErrInvalid
	}
	key := string(unsafe.Slice(c.Blob, 64))
	if !validDigest(key) {
		return "", os.ErrInvalid
	}
	return key, nil
}
func storeVTKey(targetName, key string) error {
	target := syscall.StringToUTF16Ptr(targetName)
	if key == "" {
		ok, _, err := registryLib.NewProc("CredDeleteW").Call(uintptr(unsafe.Pointer(target)), 1, 0)
		if ok == 0 && !errors.Is(err, syscall.Errno(1168)) {
			return err
		}
		return nil
	}
	if !validDigest(key) {
		return os.ErrInvalid
	}
	data := []byte(key)
	defer clear(data)
	c := reviewCredential{Kind: 1, Target: target, Length: uint32(len(data)), Blob: &data[0], Persist: 2, User: syscall.StringToUTF16Ptr("Shifrus")}
	ok, _, err := registryLib.NewProc("CredWriteW").Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(c)
	if ok == 0 {
		return err
	}
	return nil
}

type trustFile struct {
	size    uint32
	name    *uint16
	handle  uintptr
	subject *syscall.GUID
}
type trustCheck struct {
	size                   uint32
	callback, client       uintptr
	ui, revocation, choice uint32
	file                   *trustFile
	action                 uint32
	state                  uintptr
	url                    *uint16
	flags, uiContext       uint32
	signatureSettings      uintptr
}
type signerChain struct {
	size  uint32
	time  syscall.Filetime
	count uint32
	certs *struct {
		size uint32
		cert uintptr
	}
}

func reviewSignature(f *os.File) (string, string) {
	dll := browser.SystemDLL("wintrust.dll")
	verify := dll.NewProc("WinVerifyTrust")
	action := syscall.GUID{Data1: 0x00aac56b, Data2: 0xcd44, Data3: 0x11d0, Data4: [8]byte{0x8c, 0xc2, 0, 0xc0, 0x4f, 0xc2, 0x95, 0xee}}
	input := trustFile{name: syscall.StringToUTF16Ptr(f.Name()), handle: f.Fd()}
	input.size = uint32(unsafe.Sizeof(input))
	// WTD_UI_NONE, WTD_CHOICE_FILE, WTD_CACHE_ONLY_URL_RETRIEVAL.
	data := trustCheck{ui: 2, choice: 1, file: &input, action: 1, flags: 0x1000}
	data.size = uint32(unsafe.Sizeof(data))
	call := func() uint32 {
		rc, _, _ := verify.Call(^uintptr(0), uintptr(unsafe.Pointer(&action)), uintptr(unsafe.Pointer(&data)))
		runtime.KeepAlive(input)
		runtime.KeepAlive(f)
		return uint32(rc)
	}
	rc := call()
	defer func() { data.action = 2; call() }()
	switch rc {
	case 0x800b0100:
		return "unsigned", ""
	case 0x80096010, 0x800b010c, 0x800b0111:
		return "invalid", ""
	case 0:
	default:
		return "unverified", ""
	}
	// The signer comes from the provider state just verified for this handle.
	getProvider := dll.NewProc("WTHelperProvDataFromStateData")
	getSigner := dll.NewProc("WTHelperGetProvSignerFromChain")
	if data.state == 0 || getProvider.Find() != nil || getSigner.Find() != nil {
		return "valid", ""
	}
	state, _, _ := getProvider.Call(data.state)
	if state == 0 {
		return "valid", ""
	}
	ptr, _, _ := getSigner.Call(state, 0, 0, 0)
	if ptr == 0 {
		return "valid", ""
	}
	signer := *(**signerChain)(unsafe.Pointer(&ptr))
	if signer.count == 0 || signer.certs == nil || signer.certs.cert == 0 {
		return "valid", ""
	}
	buf := make([]uint16, 512)
	n, _, _ := browser.SystemDLL("crypt32.dll").NewProc("CertGetNameStringW").Call(signer.certs.cert, 4, 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n < 2 || n >= uintptr(len(buf)) {
		return "valid", ""
	}
	return "valid", safeDisplayName(syscall.UTF16ToString(buf))
}

// Resolve system folders from Windows, never from a caller or PATH.
func reviewFolder(id uintptr) string {
	var path [260]uint16
	hr, _, _ := browser.SystemDLL("shell32.dll").NewProc("SHGetFolderPathW").Call(0, id, 0, 0, uintptr(unsafe.Pointer(&path[0])))
	if hr != 0 {
		return ""
	}
	return syscall.UTF16ToString(path[:])
}

func defenderReview(selected *os.File) string {
	path := selected.Name()
	dir := filepath.Join(reviewFolder(0x26), "Windows Defender")
	exe := filepath.Join(dir, "MpCmdRun.exe")
	if !unredirected(exe) || !unredirected(path) {
		return "unavailable"
	}
	file, e := lockedReviewFile(exe)
	if e != nil {
		return "unavailable"
	}
	defer file.Close()
	if status, _ := reviewSignature(file); status != "valid" {
		return "unavailable"
	}
	args := "-Scan -ScanType 3 -File " + syscall.EscapeArg(path)
	request := shieldShellInfo{mask: 0x40 | 0x100 | 0x400, verb: syscall.StringToUTF16Ptr("runas"),
		file: syscall.StringToUTF16Ptr(exe), args: syscall.StringToUTF16Ptr(args), dir: syscall.StringToUTF16Ptr(dir)}
	request.size = uint32(unsafe.Sizeof(request))
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ok, _, err := browser.SystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&request)))
	runtime.KeepAlive(request)
	if ok == 0 || request.process == 0 {
		if errors.Is(err, syscall.Errno(1223)) {
			return "cancel"
		}
		return "unavailable"
	}
	// Keep the reviewed file protected from replacement until after the
	// elevated process starts. Release it before Defender may quarantine it.
	selected.Close()
	h := syscall.Handle(request.process)
	defer syscall.CloseHandle(h)
	result, e := syscall.WaitForSingleObject(h, 90000)
	if e != nil || result != syscall.WAIT_OBJECT_0 {
		return "pending"
	}
	var code uint32
	if syscall.GetExitCodeProcess(h, &code) != nil {
		return "unknown"
	}
	// Code 0 includes both no threats and completed remediation.
	if code == 0 {
		return "complete"
	}
	if code == 2 {
		return "attention"
	}
	return "unknown"
}
