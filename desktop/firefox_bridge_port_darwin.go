package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

func firefoxPipes() bool {
	for _, file := range []*os.File{os.Stdin, os.Stdout} {
		if file == nil {
			return false
		}
		info, err := file.Stat()
		if err != nil || info.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 {
			return false
		}
	}
	return true
}

// Each open descriptor holds one shared advisory lock. The kernel drops
// locks on crash. Files are empty, scoped to this user and executable, and
// never contain site names, settings, profile names or browsing activity.
func (b *firefoxBridge) lockName(marker string) string {
	scope := b.manifest + "\x00" + b.exe
	if marker != "" {
		scope += "\x00" + strconv.FormatInt(b.generation, 10) + "\x00" + marker
	}
	return filepath.Join(b.locks, shieldDigest([]byte(scope))+".lock")
}

func (b *firefoxBridge) lockFile(marker string, create bool) (*os.File, error) {
	if !localFirefoxPath(b.manifest) || !localFirefoxPath(b.exe) {
		return nil, os.ErrInvalid
	}
	if err := firefoxPrivateFolder(b.locks); err != nil {
		return nil, err
	}
	flags := os.O_RDWR | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if create {
		if err := os.MkdirAll(b.locks, 0700); err != nil {
			return nil, err
		}
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(b.lockName(marker), flags, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !firefoxPrivateFile(info) || info.Size() != 0 {
		_ = f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func (b *firefoxBridge) retainAck(marker string) func() {
	// A concurrent final release may have unlinked the old lock. In this
	// case acquire the replacement instead of holding a detached inode.
	for attempt := 0; attempt < 3; attempt++ {
		f, err := b.lockFile(marker, true)
		if err != nil {
			return nil
		}
		fd := int(f.Fd())
		if syscall.Flock(fd, syscall.LOCK_SH|syscall.LOCK_NB) != nil {
			_ = f.Close()
			continue
		}
		opened, err := f.Stat()
		current, e := os.Lstat(f.Name())
		if err != nil || e != nil || !os.SameFile(opened, current) {
			_ = f.Close()
			continue
		}
		now := syscall.NsecToTimeval(time.Now().UnixNano())
		if syscall.Futimes(fd, []syscall.Timeval{now, now}) != nil {
			_ = f.Close()
			return nil
		}
		return sync.OnceFunc(func() {
			defer f.Close()
			if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) == nil {
				if st, err := os.Lstat(f.Name()); err == nil && os.SameFile(opened, st) {
					_ = os.Remove(f.Name())
				}
			}
		})
	}
	return nil
}

func (b *firefoxBridge) lockHeld(marker string) bool {
	f, err := b.lockFile(marker, false)
	if err != nil {
		return false
	}
	defer f.Close()
	if !errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		return false
	}
	if marker == "" {
		return true
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	age := time.Since(info.ModTime())
	return age >= -firefoxPulse && age < 3*firefoxPulse
}

func (b *firefoxBridge) beginSession() func() {
	if release := b.retainAck(""); release != nil {
		return release
	}
	return func() {}
}

func (b *firefoxBridge) sessionOpen() bool { return b.lockHeld("") }

func (b *firefoxBridge) profileStatus() (firefoxAck, bool) {
	if _, err := os.Lstat(b.locks); err != nil {
		return firefoxAck{}, false
	}
	var result firefoxAck
	mixed := false
	for _, state := range []string{"blocked", "on", "off"} {
		for _, claude := range []string{"", "blocked", "on", "off"} {
			ack := firefoxAck{State: state, Claude: claude}
			if b.lockHeld(ack.key()) {
				mixed = result.State != ""
				result.merge(ack)
			}
		}
	}
	if result.State != "" && b.lockHeld("pending") {
		return firefoxAck{}, true
	}
	return result, mixed
}
