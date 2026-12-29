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
	"unicode/utf8"
)

type firefoxBridge struct {
	mu                   sync.Mutex
	manifest, exe, locks string
	generation           int64
}

func newFirefoxBridge() *firefoxBridge {
	config, _ := os.UserConfigDir()
	exe, _ := os.Executable()
	return macFirefoxBridge(config, exe)
}

func macFirefoxBridge(config, exe string) *firefoxBridge {
	b := &firefoxBridge{exe: exe}
	if localFirefoxPath(config) {
		b.manifest = filepath.Join(config, "Mozilla", "NativeMessagingHosts", firefoxHostName+".json")
		b.locks = filepath.Join(config, "shifrus", "firefox-session")
	}
	return b
}

func localFirefoxPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && utf8.ValidString(path) && !strings.ContainsAny(path, "\x00\r\n")
}

func sameFirefoxPath(a, b string) bool { return a == b }

func isFirefoxProcess(path string) bool {
	if !localFirefoxPath(path) {
		return false
	}
	return strings.HasSuffix(path, ".app/Contents/MacOS/firefox") || strings.HasSuffix(path, ".app/Contents/MacOS/firefox-bin")
}

// Firefox only loads a per-user manifest here. Refuse aliases, a shared
// writable directory or a manifest that could be a FIFO or a hard link.
func firefoxPrivateFolder(dir string) error {
	if !localFirefoxPath(dir) {
		return os.ErrInvalid
	}
	parent := filepath.Dir(dir)
	for _, path := range []string{filepath.Dir(parent), parent, dir} {
		st, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return os.ErrInvalid
		}
	}
	return nil
}

func firefoxPrivateFile(st os.FileInfo) bool {
	if !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 {
		return false
	}
	metadata := st.Sys().(*syscall.Stat_t)
	return metadata.Uid == uint32(os.Getuid()) && metadata.Nlink == 1
}

func (b *firefoxBridge) owner() (string, error) {
	if !localFirefoxPath(b.manifest) || filepath.Base(b.manifest) != firefoxHostName+".json" {
		return "", os.ErrInvalid
	}
	if err := firefoxPrivateFolder(filepath.Dir(b.manifest)); err != nil {
		return "", err
	}
	f, err := os.OpenFile(b.manifest, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !firefoxPrivateFile(st) || st.Size() > 128<<10 {
		return "", os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, (128<<10)+1))
	var m firefoxManifest
	if err != nil || json.Unmarshal(data, &m) != nil || !localFirefoxPath(m.Path) || !bytes.Equal(data, firefoxBytes(m.Path)) {
		return "", os.ErrInvalid
	}
	return m.Path, nil
}

func createFirefoxManifest(src, dst string) error {
	// Both names are in the same folder. Link fails if another writer
	// created the destination after our last check. writeManifest unlinks src.
	return os.Link(src, dst)
}

func (b *firefoxBridge) current() bool {
	path, err := b.owner()
	return err == nil && path != "" && path == b.exe
}

func (b *firefoxBridge) manifestGeneration() int64 {
	info, err := os.Lstat(b.manifest)
	if err != nil || !firefoxPrivateFile(info) {
		return 0
	}
	meta := info.Sys().(*syscall.Stat_t)
	return firefoxGeneration(meta.Ino, meta.Birthtimespec.Nano(), info.ModTime().UnixNano())
}

func (b *firefoxBridge) action(action string) firefoxStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !localFirefoxPath(b.manifest) || !localFirefoxPath(b.exe) {
		return firefoxStatus{Error: "unsupported"}
	}
	owner, err := b.owner()
	if err != nil {
		return firefoxStatus{Error: "conflict"}
	}
	switch action {
	case "status":
	case "register":
		if st, e := os.Lstat(b.exe); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
			return firefoxStatus{Error: "unsupported"}
		}
		if owner != b.exe && b.writeManifest(owner) != nil {
			return firefoxStatus{Error: "write"}
		}
		if !b.current() {
			return firefoxStatus{Error: "write"}
		}
		owner = b.exe
	case "remove":
		if owner != "" {
			if now, e := b.owner(); e != nil || now != owner || os.Remove(b.manifest) != nil {
				return firefoxStatus{Error: "write"}
			}
		}
		return firefoxStatus{}
	default:
		return firefoxStatus{Error: "invalid"}
	}
	return b.bridgeStatus(owner != "", owner != "" && owner != b.exe)
}

func firefoxProtectionMode(h changeHistory) firefoxMode {
	return firefoxMode{Enabled: h.browserProtection(), Claude: h.claudeProtection()}
}
