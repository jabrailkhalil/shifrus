package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"shifrus/internal/browser"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// The normal Windows per-user startup list. Never modify StartupApproved,
// policies, machine-wide settings or a command owned by another application.
var settingsShellFolder = browser.SystemDLL("shell32.dll").NewProc("SHGetFolderPathW")

const loginRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const loginValue = "Shifrus"

type loginStatus struct {
	Enabled bool   `json:"enabled"`
	Error   string `json:"error,omitempty"`
}
type loginPreference struct {
	mu              sync.Mutex
	command, marker string
	read            func() (string, error)
	replace         func(old, next string) error
}

func loginCommand(exe string) string {
	if !localWindowsPath(exe) || !strings.EqualFold(filepath.Ext(exe), ".exe") || strings.ContainsAny(exe, "\"\r\n\x00") {
		return ""
	}
	cmd := "\"" + exe + "\" --tray"
	if len(utf16.Encode([]rune(cmd))) > 259 {
		return ""
	}
	return cmd
}

func readLoginValue(key syscall.Handle) (string, error) {
	var buf [512]uint16
	size := uint32(len(buf) * 2)
	var kind uint32
	err := syscall.RegQueryValueEx(key, syscall.StringToUTF16Ptr(loginValue), nil, &kind, (*byte)(unsafe.Pointer(&buf[0])), &size)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if kind != syscall.REG_SZ || size < 4 || size > 1024 || size%2 != 0 || buf[size/2-1] != 0 {
		return "", os.ErrInvalid
	}
	for _, u := range buf[:size/2-1] {
		if u == 0 {
			return "", os.ErrInvalid
		}
	}
	return syscall.UTF16ToString(buf[:size/2]), nil
}
func readLogin() (string, error) {
	key, err := openPreference(syscall.HKEY_CURRENT_USER, loginRunKey, syscall.KEY_QUERY_VALUE|syscall.KEY_WOW64_64KEY)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(key)
	return readLoginValue(key)
}
func replaceLogin(old, next string) error {
	path, name := syscall.StringToUTF16Ptr(loginRunKey), syscall.StringToUTF16Ptr(loginValue)
	var key syscall.Handle
	code, _, _ := registryLib.NewProc("RegCreateKeyExW").Call(syscall.HKEY_CURRENT_USER, uintptr(unsafe.Pointer(path)), 0, 0, 0, syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE|syscall.KEY_WOW64_64KEY, 0, uintptr(unsafe.Pointer(&key)), 0)
	if code != 0 {
		return syscall.Errno(code)
	}
	defer syscall.RegCloseKey(key)
	current, e := readLoginValue(key)
	if e != nil || current != old {
		return errMismatch
	}
	if next == "" {
		code, _, _ = deleteRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)))
	} else {
		data, err := syscall.UTF16FromString(next)
		if err != nil {
			return err
		}
		code, _, _ = setRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

// Do not register an unpacked test copy or a temporary/extracted executable.
// In particular a redirected APPDATA test profile shares the real HKCU hive.
func loginForCurrentUser() *loginPreference {
	l := &loginPreference{read: readLogin, replace: replaceLogin}
	home, err := os.UserCacheDir()
	exe, e := os.Executable()
	if err != nil || e != nil || !localWindowsPath(home) {
		return l
	}
	var buffer [syscall.MAX_PATH]uint16
	code, _, _ := settingsShellFolder.Call(0, 0x1c, 0, 0, uintptr(unsafe.Pointer(&buffer[0]))) // CSIDL_LOCAL_APPDATA
	if code != 0 || !strings.EqualFold(home, syscall.UTF16ToString(buffer[:])) {
		return l
	}
	tmp := strings.TrimRight(os.TempDir(), "\\/") + "\\"
	if strings.HasPrefix(strings.ToLower(exe), strings.ToLower(tmp)) || strings.HasSuffix(strings.ToLower(exe), ".test.exe") {
		return l
	}
	l.marker = filepath.Join(home, "Shifrus", "login.json")
	l.command = loginCommand(exe)
	return l
}

type loginRecord struct {
	Command string `json:"command"`
}

func (l *loginPreference) remember() error {
	if err := os.MkdirAll(filepath.Dir(l.marker), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(loginRecord{l.command})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(l.marker), ".login-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), l.marker)
}
func (l *loginPreference) run(action string) loginStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.command == "" || l.marker == "" {
		return loginStatus{Error: "location"}
	}
	old, err := l.read()
	if err != nil {
		return loginStatus{Error: "read"}
	}
	var record loginRecord
	raw, e := os.ReadFile(l.marker)
	first := errors.Is(e, os.ErrNotExist)
	if !first && (e != nil || len(raw) > 2048 || json.Unmarshal(raw, &record) != nil) {
		return loginStatus{Enabled: old == l.command, Error: "read"}
	}
	// If the user removed the login item outside Shifrus, leave it off.
	ours := old != "" && strings.EqualFold(old, l.command)
	prior := old != "" && strings.EqualFold(old, record.Command) && strings.HasSuffix(old, "\" --tray")
	if old != "" && !ours && !prior {
		return loginStatus{Error: "conflict"}
	}
	status := loginStatus{Enabled: ours}
	if prior && !ours {
		status.Error = "moved"
	}
	switch action {
	case "status":
		return status
	case "first":
		if !first {
			return status
		}
		action = "enable"
	case "enable", "disable":
	default:
		return loginStatus{Error: "invalid"}
	}
	want := l.command
	if action == "disable" {
		want = ""
	}
	if old != want {
		if err = l.replace(old, want); err != nil {
			status.Error = "write"
			return status
		}
		current, e := l.read()
		if e != nil || current != want {
			return loginStatus{Error: "verify"}
		}
	}
	if e := l.remember(); e != nil {
		if old != want {
			_ = l.replace(want, old)
		}
		return loginStatus{Enabled: old == l.command, Error: "write"}
	}
	return loginStatus{Enabled: want != ""}
}

func (l *loginPreference) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var q struct {
		Action string `json:"action"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || (q.Action != "status" && q.Action != "enable" && q.Action != "disable") {
		http.Error(w, "invalid", 400)
		return
	}
	writeJSON(w, 200, l.run(q.Action))
}
