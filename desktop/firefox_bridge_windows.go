package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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
	firefoxHostName  = "dev.clickn.shifrus"
	firefoxExtension = "shifrus@clickn.dev"
	firefoxRegPath   = `Software\Mozilla\NativeMessagingHosts\` + firefoxHostName
)

type firefoxManifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Path        string   `json:"path"`
	Allowed     []string `json:"allowed_extensions"`
}

func firefoxBytes(exe string) []byte {
	data, _ := json.Marshal(firefoxManifest{firefoxHostName, "Shifrus Firefox bridge", "stdio", exe, []string{firefoxExtension}})
	return data
}

type firefoxBridge struct {
	mu            sync.Mutex
	root          syscall.Handle
	manifest, exe string
	generation    int64
}
type firefoxStatus struct {
	Registered bool   `json:"registered"`
	Connected  bool   `json:"connected"`
	State      string `json:"state"`
	Claude     string `json:"claude"`
	Stale      bool   `json:"stale,omitempty"`
	Error      string `json:"error,omitempty"`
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

func (b *firefoxBridge) writeManifest(before string) error {
	dir := filepath.Dir(b.manifest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".firefox-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(firefoxBytes(b.exe))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if current, err := b.owner(); err != nil || current != before {
		return os.ErrInvalid
	}
	return os.Rename(f.Name(), b.manifest)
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
	if err != nil || keyed && owner == "" {
		return firefoxStatus{Error: "conflict"}
	}
	stale := owner != "" && !strings.EqualFold(owner, b.exe)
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
	status := firefoxStatus{Registered: keyed && !stale, Stale: stale}
	if status.Registered {
		b.generation = b.manifestGeneration()
		if b.generation == 0 {
			return firefoxStatus{Error: "conflict"}
		}
		ack := b.acknowledged()
		status.State, status.Claude = ack.State, ack.Claude
		status.Connected = status.State != ""
	}
	return status
}

// A quick remove/re-register between host polls must disconnect the old
// client even if the new manifest points at exactly the same executable.
func (b *firefoxBridge) manifestGeneration() int64 {
	metadata, err := os.Stat(b.manifest)
	if err != nil {
		return 0
	}
	return metadata.ModTime().UnixNano()
}

func (b *firefoxBridge) current() bool {
	if found, e := b.registeredKey(); e != nil || !found {
		return false
	}
	owner, e := b.owner()
	return e == nil && owner != "" && strings.EqualFold(owner, b.exe)
}

func (b *firefoxBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	action := firefoxField(http.MaxBytesReader(w, r.Body, 128), "action")
	if action != "register" && action != "remove" && action != "status" {
		writeJSON(w, 400, firefoxStatus{Error: "invalid"})
		return
	}
	result := b.action(action)
	code := 200
	if result.Error != "" {
		code = 409
	}
	writeJSON(w, code, result)
}
