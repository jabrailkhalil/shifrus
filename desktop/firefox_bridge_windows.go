package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Only the explicit register action can publish a native host. Firefox
// itself verifies the extension ID against allowed_extensions.
const (
	firefoxRegPath = `Software\Mozilla\NativeMessagingHosts\` + firefoxHostName
)

type firefoxBridge struct {
	mu            sync.Mutex
	root          syscall.Handle
	manifest, exe string
	generation    int64
}

func newFirefoxBridge() *firefoxBridge {
	b := &firefoxBridge{root: syscall.HKEY_CURRENT_USER}
	home, err := os.UserCacheDir()
	if err == nil && localWindowsPath(home) {
		b.manifest = filepath.Join(home, "Shifrus", "firefox", firefoxHostName+".json")
	}
	b.exe, _ = os.Executable()
	return b
}

func localWindowsPath(path string) bool {
	return filepath.IsAbs(path) && len(filepath.VolumeName(path)) == 2 && path == filepath.Clean(path)
}

// A foreign manifest, even with the same basename, must never be replaced.
// Requiring the canonical bytes also protects against additional extension
// IDs, unexpected launch options and duplicate JSON keys.
func (b *firefoxBridge) owner() (string, error) {
	dir := filepath.Dir(b.manifest)
	for _, p := range []string{filepath.Dir(dir), dir, b.manifest} {
		n, err := syscall.UTF16PtrFromString(p)
		if err != nil {
			return "", err
		}
		attr, err := syscall.GetFileAttributes(n)
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
			return "", nil
		}
		if err != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return "", os.ErrInvalid
		}
	}
	f, err := os.Open(b.manifest)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var m firefoxManifest
	data, err := io.ReadAll(io.LimitReader(f, 128<<10))
	if err != nil || json.Unmarshal(data, &m) != nil || !localWindowsPath(m.Path) || !strings.EqualFold(filepath.Ext(m.Path), ".exe") || !bytes.Equal(data, firefoxBytes(m.Path)) {
		return "", os.ErrInvalid
	}
	return m.Path, nil
}

// Require a single REG_SZ default value and no subkeys. Do not follow a
// registry link in place of our key and never recursively delete a key.
func (b *firefoxBridge) registeredKey() (bool, error) {
	n := syscall.StringToUTF16Ptr(firefoxRegPath)
	var key syscall.Handle
	err := syscall.RegOpenKeyEx(b.root, n, 8, syscall.KEY_QUERY_VALUE|syscall.KEY_WOW64_32KEY, &key) // REG_OPTION_OPEN_LINK
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer syscall.RegCloseKey(key)
	var subs, values uint32
	err = syscall.RegQueryInfoKey(key, nil, nil, nil, &subs, nil, nil, &values, nil, nil, nil, nil)
	if err != nil || subs != 0 || values != 1 {
		return false, os.ErrInvalid
	}
	var typ uint32
	data, err := syscall.UTF16FromString(b.manifest)
	if err != nil {
		return false, err
	}
	size := uint32(len(data) * 2)
	err = syscall.RegQueryValueEx(key, nil, nil, &typ, (*byte)(unsafe.Pointer(&data[0])), &size)
	if err != nil || typ != syscall.REG_SZ || size < 2 || size > uint32(len(data)*2) || size%2 != 0 || data[size/2-1] != 0 {
		return false, os.ErrInvalid
	}
	for _, ch := range data[:size/2-1] {
		if ch == 0 {
			return false, os.ErrInvalid
		}
	}
	if !strings.EqualFold(syscall.UTF16ToString(data[:size/2]), b.manifest) {
		return false, os.ErrInvalid
	}
	return true, nil
}

func (b *firefoxBridge) deleteKey() error {
	n := syscall.StringToUTF16Ptr(firefoxRegPath)
	code, _, _ := registryLib.NewProc("RegDeleteKeyExW").Call(uintptr(b.root), uintptr(unsafe.Pointer(n)), syscall.KEY_WOW64_32KEY, 0)
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func (b *firefoxBridge) createKey() error {
	n := syscall.StringToUTF16Ptr(firefoxRegPath)
	path, err := syscall.UTF16FromString(b.manifest)
	if err != nil {
		return err
	}
	var key syscall.Handle
	var disposition uint32
	code, _, _ := registryLib.NewProc("RegCreateKeyExW").Call(uintptr(b.root), uintptr(unsafe.Pointer(n)), 0, 0, 0, syscall.KEY_SET_VALUE|syscall.KEY_WOW64_32KEY, 0, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&disposition)))
	if code != 0 {
		return syscall.Errno(code)
	}
	defer syscall.RegCloseKey(key)
	// Never overwrite a key created concurrently.
	if disposition != 1 {
		return os.ErrExist
	}
	code, _, _ = setRegistryValue.Call(uintptr(key), 0, 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)*2))
	if code != 0 {
		_ = b.deleteKey()
		return syscall.Errno(code)
	}
	return nil
}

func (b *firefoxBridge) action(action string) firefoxStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !localWindowsPath(b.manifest) || !localWindowsPath(b.exe) || !strings.EqualFold(filepath.Ext(b.exe), ".exe") {
		return firefoxStatus{Error: "unsupported"}
	}
	keyed, err := b.registeredKey()
	if err != nil {
		return firefoxStatus{Error: "conflict"}
	}
	owner, err := b.owner()
	if err != nil {
		return firefoxStatus{Error: "conflict"}
	}
	// LocalAppData is disposable. Repair an absent manifest only when
	// the registry still points at exactly our canonical path.
	stale := keyed && owner == "" || owner != "" && !strings.EqualFold(owner, b.exe)
	switch action {
	case "status":
	case "register":
		if owner == "" || stale {
			if b.writeManifest(owner) != nil {
				return firefoxStatus{Error: "write"}
			}
		}
		if !keyed {
			if b.createKey() != nil {
				if now, e := b.owner(); owner == "" && e == nil && now == b.exe {
					_ = os.Remove(b.manifest)
				}
				return firefoxStatus{Error: "write"}
			}
		}
		if !b.current() {
			return firefoxStatus{Error: "write"}
		}
		keyed, stale = true, false
	case "remove":
		if keyed && b.deleteKey() != nil {
			return firefoxStatus{Registered: !stale, Stale: stale, Error: "write"}
		}
		if owner != "" {
			if current, e := b.owner(); e != nil || current != owner || os.Remove(b.manifest) != nil {
				return firefoxStatus{Error: "write"}
			}
		}
		return firefoxStatus{}
	default:
		return firefoxStatus{Error: "invalid"}
	}
	return b.bridgeStatus(keyed, stale)
}

func (b *firefoxBridge) current() bool {
	if found, e := b.registeredKey(); e != nil || !found {
		return false
	}
	owner, e := b.owner()
	return e == nil && owner != "" && strings.EqualFold(owner, b.exe)
}

func (b *firefoxBridge) manifestGeneration() int64 {
	f, err := os.Open(b.manifest)
	if err != nil {
		return 0
	}
	defer f.Close()
	var info syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info) != nil {
		return 0
	}
	id := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return firefoxGeneration(id, info.CreationTime.Nanoseconds(), info.LastWriteTime.Nanoseconds())
}

// MoveFile (unlike Rename) does not overwrite a file created after owner().
func createFirefoxManifest(src, dst string) error {
	from, e := syscall.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	to, e := syscall.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	return syscall.MoveFile(from, to)
}
