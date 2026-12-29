package main

// A one-process Windows AppContainer, using standard Windows launch controls.
// It is a compatibility option for trusted portable tools, not a VM.
// There is deliberately no fallback to a normal process if anything fails.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"shifrus/internal/browser"
)

var (
	userEnvAPI      = browser.SystemDLL("userenv.dll")
	kernelAPI       = browser.SystemDLL("kernel32.dll")
	createProfile   = userEnvAPI.NewProc("CreateAppContainerProfile")
	deleteProfile   = userEnvAPI.NewProc("DeleteAppContainerProfile")
	profilePath     = userEnvAPI.NewProc("GetAppContainerFolderPath")
	freeProfilePath = browser.SystemDLL("ole32.dll").NewProc("CoTaskMemFree")
	releaseSID      = registryLib.NewProc("FreeSid")
	initializeAttrs = kernelAPI.NewProc("InitializeProcThreadAttributeList")
	updateAttr      = kernelAPI.NewProc("UpdateProcThreadAttribute")
	freeAttrs       = kernelAPI.NewProc("DeleteProcThreadAttributeList")
	newJob          = kernelAPI.NewProc("CreateJobObjectW")
	limitJob        = kernelAPI.NewProc("SetInformationJobObject")
	resumeMain      = kernelAPI.NewProc("ResumeThread")
	driveType       = kernelAPI.NewProc("GetDriveTypeW")
)

const maxPortableSize = 256 << 20

type temporaryProfile struct {
	name string
	sid  *syscall.SID
	root string
}

func (p *temporaryProfile) dispose() error {
	if p.sid == nil {
		return nil
	}
	releaseSID.Call(uintptr(unsafe.Pointer(p.sid)))
	p.sid = nil
	name, _ := syscall.UTF16PtrFromString(p.name)
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}
		hr, _, _ := deleteProfile.Call(uintptr(unsafe.Pointer(name)))
		if hr == 0 {
			return nil
		}
	}
	return errors.New("profile cleanup")
}

func (p *temporaryProfile) prepare() error {
	id, err := generateSecretHex(12)
	if err != nil {
		return err
	}
	p.name = "Shifrus.Offline." + id
	name, _ := syscall.UTF16PtrFromString(p.name)
	title, _ := syscall.UTF16PtrFromString("Shifrus Offline")
	var sid *syscall.SID
	hr, _, _ := createProfile.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), uintptr(unsafe.Pointer(title)), 0, 0, uintptr(unsafe.Pointer(&sid)))
	if hr != 0 || sid == nil {
		return fmt.Errorf("create profile: %x", hr)
	}
	// Only a profile newly created by this request may ever be deleted.
	p.sid = sid
	text, err := sid.String()
	if err != nil {
		return err
	}
	sidName, _ := syscall.UTF16PtrFromString(text)
	var raw *uint16
	hr, _, _ = profilePath.Call(uintptr(unsafe.Pointer(sidName)), uintptr(unsafe.Pointer(&raw)))
	if hr != 0 || raw == nil {
		return fmt.Errorf("profile dir: %x", hr)
	}
	defer freeProfilePath.Call(uintptr(unsafe.Pointer(raw)))
	length, _, _ := kernelAPI.NewProc("lstrlenW").Call(uintptr(unsafe.Pointer(raw)))
	if length == 0 || length > 32767 {
		return os.ErrInvalid
	}
	p.root = syscall.UTF16ToString(unsafe.Slice(raw, length))
	if !strings.EqualFold(filepath.Base(p.root), "AC") || !strings.EqualFold(filepath.Base(filepath.Dir(p.root)), p.name) || !strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(p.root))), "Packages") || !unredirected(p.root) {
		return errors.New("unexpected profile root")
	}
	return nil
}

func fixedLocal(path string) bool {
	vol := filepath.VolumeName(path)
	if !filepath.IsAbs(path) || len(vol) != 2 || vol[1] != ':' || strings.ContainsAny(path[2:], ":/") || filepath.Clean(path) != path {
		return false
	}
	root, err := syscall.UTF16PtrFromString(vol + "\\")
	if err != nil {
		return false
	}
	kind, _, _ := driveType.Call(uintptr(unsafe.Pointer(root)))
	return kind == 3 // DRIVE_FIXED
}

func unredirected(path string) bool {
	if !fixedLocal(path) {
		return false
	}
	// Inspect ancestors first so a link cannot redirect the next lookup.
	parts := strings.Split(path[3:], "\\")
	current := path[:3]
	for _, component := range parts {
		current = filepath.Join(current, component)
		name, err := syscall.UTF16PtrFromString(current)
		if err != nil {
			return false
		}
		attrs, err := syscall.GetFileAttributes(name)
		if err != nil || attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false
		}
	}
	return true
}

var errDownloaded = errors.New("internet or unreadable zone marker")
var errPortable = errors.New("unsupported file")

// Never take a name from an API request. Keep the chosen file open without
// sharing write or delete access during each read. Confirm identity again on launch.
func portableSource(path string) (*os.File, error) {
	if !fixedLocal(path) || !strings.EqualFold(filepath.Ext(path), ".exe") || !unredirected(path) || !filepath.IsLocal(filepath.Base(path)) {
		return nil, errPortable
	}
	if self, err := os.Executable(); err != nil || strings.EqualFold(self, path) {
		return nil, errPortable
	}
	winDir := filepath.Dir(filepath.Dir(kernelAPI.Name))
	if strings.HasPrefix(strings.ToLower(path), strings.ToLower(winDir)+"\\") {
		return nil, errPortable
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 64 || info.Size() > maxPortableSize {
		f.Close()
		return nil, errPortable
	}
	// Keep Windows' download precautions intact. Do not copy a file with
	// a Zone.Identifier stream, even if its contents cannot be inspected.
	zone, err := os.Open(path + ":Zone.Identifier")
	if err == nil {
		zone.Close()
	}
	if !errors.Is(err, os.ErrNotExist) {
		f.Close()
		return nil, errDownloaded
	}
	var header [64]byte
	if _, err = f.ReadAt(header[:], 0); err != nil || string(header[:2]) != "MZ" {
		f.Close()
		return nil, errPortable
	}
	var pe [24]byte
	if _, err = f.ReadAt(pe[:], int64(binary.LittleEndian.Uint32(header[60:]))); err != nil || string(pe[:4]) != "PE\x00\x00" || binary.LittleEndian.Uint16(pe[22:])&0x2002 != 2 {
		f.Close()
		return nil, errPortable
	}
	return f, nil
}

func (p *temporaryProfile) stage(source *os.File) (string, error) {
	dir := filepath.Join(p.root, "LocalState")
	for _, child := range []string{"LocalState", "Temp", "RoamingState"} {
		folder := filepath.Join(p.root, child)
		if err := os.MkdirAll(folder, 0700); err != nil {
			return "", err
		}
		if !unredirected(folder) {
			return "", os.ErrInvalid
		}
	}
	path := filepath.Join(dir, filepath.Base(source.Name()))
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(source, maxPortableSize+1))
	closeErr := out.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > maxPortableSize {
		return "", errPortable
	}
	return path, nil
}

type capList struct {
	sid             *syscall.SID
	caps            *syscall.SIDAndAttributes
	count, reserved uint32
}
type startupEx struct {
	syscall.StartupInfo
	attrs unsafe.Pointer
}

func makeJob() (syscall.Handle, error) {
	job, _, err := newJob.Call(0, 0)
	if job == 0 {
		return 0, err
	}
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION. Use the documented offsets on
	// x86 and x64. No descendants and terminate the single child on job close.
	var limits [144]byte
	size, maxProcs := 144, 40
	if unsafe.Sizeof(job) == 4 {
		size, maxProcs = 112, 28
	}
	binary.LittleEndian.PutUint32(limits[16:], 0x2000|0x8)
	binary.LittleEndian.PutUint32(limits[maxProcs:], 1)
	ok, _, err := limitJob.Call(job, 9, uintptr(unsafe.Pointer(&limits[0])), uintptr(size))
	if ok == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return 0, err
	}
	// Restrict cross-job UI, clipboard read/write and system-wide UI changes.
	const jobObjectBasicUIRestrictions = 4
	restrictions := uint32(0xff)
	ok, _, err = limitJob.Call(job, jobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&restrictions)), 4)
	if ok == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return 0, err
	}
	return syscall.Handle(job), nil
}

func privateEnvironment(base string) []uint16 {
	system := filepath.Dir(kernelAPI.Name)
	win := filepath.Dir(system)
	// Windows derives the package Temp folder from LOCALAPPDATA by appending
	// Packages/<name>/AC/Temp. Access is still checked against the container SID.
	// No inherited tokens, cloud client settings, proxy credentials or personal
	// environment variables. Windows may additionally supply system values.
	entries := []string{"APPDATA=" + filepath.Join(base, "RoamingState"), "LOCALAPPDATA=" + filepath.Dir(filepath.Dir(filepath.Dir(base))), "PATH=" + system,
		"SystemDrive=" + filepath.VolumeName(win), "SystemRoot=" + win, "TEMP=" + filepath.Join(base, "Temp"), "TMP=" + filepath.Join(base, "Temp"),
		"USERPROFILE=" + base, "WINDIR=" + win}
	return utf16.Encode([]rune(strings.Join(entries, "\x00") + "\x00\x00"))
}

func startContained(path string, p *temporaryProfile, job syscall.Handle) (syscall.ProcessInformation, error) {
	var proc syscall.ProcessInformation
	var size uintptr
	initializeAttrs.Call(0, 2, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 || size > 1<<20 {
		return proc, os.ErrInvalid
	}
	list := make([]byte, size)
	si := startupEx{attrs: unsafe.Pointer(&list[0])}
	si.Cb = uint32(unsafe.Sizeof(si))
	ok, _, err := initializeAttrs.Call(uintptr(si.attrs), 2, 0, uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return proc, err
	}
	defer func() { freeAttrs.Call(uintptr(si.attrs)) }()
	security := capList{sid: p.sid} // zero capabilities, in particular no network
	ok, _, err = updateAttr.Call(uintptr(si.attrs), 0, 0x20009, uintptr(unsafe.Pointer(&security)), unsafe.Sizeof(security), 0, 0)
	if ok == 0 {
		return proc, err
	}
	ok, _, err = updateAttr.Call(uintptr(si.attrs), 0, 0x2000d, uintptr(unsafe.Pointer(&job)), unsafe.Sizeof(job), 0, 0)
	if ok == 0 {
		return proc, err
	}
	exe, _ := syscall.UTF16PtrFromString(path)
	line, _ := syscall.UTF16PtrFromString(syscall.EscapeArg(path))
	dir, _ := syscall.UTF16PtrFromString(filepath.Dir(path))
	env := privateEnvironment(p.root)
	const flags = 0x80000 | 0x400 | 4 // extended startup, Unicode, suspended pending token validation
	// Use a restricted copy of our own token. Never borrow another process token.
	self, e := syscall.GetCurrentProcess()
	if e != nil {
		return proc, e
	}
	var own, limited syscall.Token
	if e = syscall.OpenProcessToken(self, syscall.TOKEN_QUERY|syscall.TOKEN_DUPLICATE|syscall.TOKEN_ASSIGN_PRIMARY, &own); e != nil {
		return proc, e
	}
	defer own.Close()
	const disableMaxPrivilegeAndLUA = 1 | 4
	ok, _, err = registryLib.NewProc("CreateRestrictedToken").Call(uintptr(own), disableMaxPrivilegeAndLUA, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&limited)))
	if ok == 0 {
		return proc, err
	}
	defer limited.Close()
	err = syscall.CreateProcessAsUser(limited, exe, line, nil, nil, false, flags, &env[0], dir, &si.StartupInfo, &proc)
	runtime.KeepAlive(&security)
	runtime.KeepAlive(&job)
	runtime.KeepAlive(list)
	return proc, err
}

func validateContainer(process syscall.Handle, want *syscall.SID) error {
	var token syscall.Token
	if err := syscall.OpenProcessToken(process, syscall.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	var length uint32
	var value [64]uintptr
	read := func(kind uint32) error {
		return syscall.GetTokenInformation(token, kind, (*byte)(unsafe.Pointer(&value[0])), uint32(unsafe.Sizeof(value)), &length)
	}
	var elevation uint32
	if err := syscall.GetTokenInformation(token, 20, (*byte)(unsafe.Pointer(&elevation)), 4, &length); err != nil || length != 4 || elevation != 0 {
		return errors.New("expected non-elevated token")
	}
	if read(25) != nil || uintptr(length) < unsafe.Sizeof(uintptr(0)) {
		return errors.New("missing integrity level")
	}
	label := *(**syscall.SID)(unsafe.Pointer(&value[0]))
	if label == nil {
		return errors.New("empty integrity level")
	}
	level, err := label.String()
	if err != nil || level != "S-1-16-4096" {
		return errors.New("expected low integrity")
	}
	if read(29) != nil || length < 4 || uint32(value[0]) != 1 {
		return errors.New("not an app container")
	}
	if read(30) != nil || length < 4 || uint32(value[0]) != 0 {
		return errors.New("unexpected capabilities")
	}
	if read(31) != nil || uintptr(length) < unsafe.Sizeof(uintptr(0)) {
		return errors.New("missing container id")
	}
	sid := *(**syscall.SID)(unsafe.Pointer(&value[0]))
	if sid == nil {
		return errors.New("empty container id")
	}
	a, err := sid.String()
	b, other := want.String()
	if err != nil || other != nil || a != b {
		return errors.New("wrong container id")
	}
	return nil
}

func containedProcess(ctx context.Context, path string, p *temporaryProfile, ready func()) (uint32, error) {
	job, err := makeJob()
	if err != nil {
		return 0, fmt.Errorf("job: %w", err)
	}
	proc, err := startContained(path, p, job)
	if err != nil {
		syscall.CloseHandle(job)
		return 0, fmt.Errorf("create: %w", err)
	}
	defer syscall.CloseHandle(proc.Process)
	defer syscall.CloseHandle(proc.Thread)
	// On cancellation wait for the process to release its files before deleting
	// the disposable profile. A normal exit also releases the last job handle.
	defer func() {
		syscall.CloseHandle(job)
		syscall.WaitForSingleObject(proc.Process, 2500)
	}()
	if err = validateContainer(proc.Process, p.sid); err != nil {
		return 0, err
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	resumed, _, why := resumeMain.Call(uintptr(proc.Thread))
	if uint32(resumed) != 1 {
		return 0, fmt.Errorf("resume: %w", why)
	}
	ready()
	for {
		result, err := syscall.WaitForSingleObject(proc.Process, 300)
		if err != nil {
			return 0, err
		}
		if result == syscall.WAIT_OBJECT_0 {
			var code uint32
			err = syscall.GetExitCodeProcess(proc.Process, &code)
			return code, err
		}
		if ctx.Err() != nil {
			// Only the child we created, which is already in its own kill-on-close job.
			return 0, ctx.Err()
		}
	}
}
