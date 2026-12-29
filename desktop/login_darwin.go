package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const macLoginLabel = "app.shifrus.login"

type loginStatus struct {
	Enabled bool   `json:"enabled"`
	Error   string `json:"error,omitempty"`
}

type loginPreference struct {
	mu   sync.Mutex
	home string
	exe  string
}

func loginForCurrentUser() *loginPreference {
	home, err := os.UserHomeDir()
	exe, e := os.Executable()
	if err != nil || e != nil {
		return &loginPreference{}
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return &loginPreference{}
	}
	return &loginPreference{home: home, exe: exe}
}

// Keep launchd's arguments separate. The path never passes through a shell.
// Avoid registering CI executables, mounted disk images and translocated apps.
func macLoginDocument(exe string) []byte {
	bin := filepath.Dir(exe)
	contents := filepath.Dir(bin)
	bundle := filepath.Dir(contents)
	if !filepath.IsAbs(exe) || exe != filepath.Clean(exe) ||
		!strings.EqualFold(filepath.Base(exe), "shifrus") || filepath.Base(bin) != "MacOS" ||
		filepath.Base(contents) != "Contents" || !strings.EqualFold(filepath.Ext(bundle), ".app") ||
		strings.ContainsAny(exe, "\x00\r\n") || strings.HasPrefix(exe, "/Volumes/") ||
		strings.Contains(exe, "/AppTranslocation/") || strings.HasPrefix(exe, "/private/var/folders/") ||
		strings.HasPrefix(exe, "/private/tmp/") || strings.HasPrefix(exe, "/tmp/") {
		return nil
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	buf.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	buf.WriteString("<plist version=\"1.0\"><dict>\n")
	buf.WriteString("<key>Label</key><string>" + macLoginLabel + "</string>\n")
	buf.WriteString("<key>ProgramArguments</key><array><string>")
	if xml.EscapeText(&buf, []byte(exe)) != nil {
		return nil
	}
	buf.WriteString("</string><string>--tray</string></array>\n")
	buf.WriteString("<key>LimitLoadToSessionType</key><string>Aqua</string>\n")
	buf.WriteString("<key>RunAtLoad</key><true/>\n</dict></plist>\n")
	return buf.Bytes()
}

func readMacLogin(file string, want []byte) (os.FileInfo, string) {
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, "read"
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(want)) ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, "conflict"
	}
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, "read"
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, "conflict"
	}
	got, err := io.ReadAll(io.LimitReader(f, int64(len(want)+1)))
	if err != nil {
		return nil, "read"
	}
	if !bytes.Equal(got, want) {
		return nil, "conflict"
	}
	return info, ""
}

func writeMacLogin(file string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(file), ".shifrus-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	// Link fails atomically if another program created this name in the meantime.
	return os.Link(f.Name(), file)
}

func (l *loginPreference) run(action string) loginStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	if action != "enable" && action != "disable" && action != "status" {
		return loginStatus{Error: "invalid"}
	}
	want := macLoginDocument(l.exe)
	if len(want) == 0 || !filepath.IsAbs(l.home) {
		return loginStatus{Error: "location"}
	}
	library := filepath.Join(l.home, "Library")
	directory := filepath.Join(library, "LaunchAgents")
	for _, folder := range []string{l.home, library, directory} {
		info, err := os.Lstat(folder)
		if errors.Is(err, os.ErrNotExist) && folder == directory {
			if action != "enable" {
				return loginStatus{}
			}
			if err = os.Mkdir(directory, 0700); err != nil {
				return loginStatus{Error: "write"}
			}
			info, err = os.Lstat(folder)
		}
		if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return loginStatus{Error: "location"}
		}
	}
	file := filepath.Join(directory, macLoginLabel+".plist")
	existing, issue := readMacLogin(file, want)
	if issue != "" {
		return loginStatus{Error: issue}
	}
	if action == "status" || (action == "enable") == (existing != nil) {
		return loginStatus{Enabled: existing != nil}
	}
	if action == "enable" {
		if err := writeMacLogin(file, want); err != nil {
			return loginStatus{Error: "write"}
		}
	} else {
		current, issue := readMacLogin(file, want)
		if issue != "" || current == nil || !os.SameFile(existing, current) {
			return loginStatus{Error: "conflict"}
		}
		if err := os.Remove(file); err != nil {
			return loginStatus{Enabled: true, Error: "write"}
		}
	}
	actual, issue := readMacLogin(file, want)
	if issue != "" || (actual != nil) != (action == "enable") {
		return loginStatus{Error: "verify"}
	}
	return loginStatus{Enabled: actual != nil}
}

func (l *loginPreference) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var request struct {
		Action string `json:"action"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF ||
		(request.Action != "status" && request.Action != "enable" && request.Action != "disable") {
		http.Error(w, "invalid", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, l.run(request.Action))
}
