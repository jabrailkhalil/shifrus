//go:build darwin && cgo

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"shifrus/internal/browser"
)

// Hold the descriptor for the whole UI lifetime, including hidden windows.
// The lock survives a stale lock file and is released on process termination.
func claimUI() (func(), error) {
	release, err := macLock(browser.DataDir())
	if err == nil && release == nil {
		if smokeUI {
			return nil, errors.New("another Shifrus instance is already running")
		}
		notifyMacInstance()
	}
	return release, err
}

func macLock(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return nil, fmt.Errorf("invalid Shifrus profile directory")
	}
	file, err := os.OpenFile(filepath.Join(dir, "ui.lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		file.Close()
		return nil, errors.New("invalid Shifrus lock file")
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}

func restoreUI(_ *exec.Cmd, _ int, _ bool) bool {
	showMacPanel()
	return true
}

func panelWindow(_ *exec.Cmd) uintptr { return 0 }
func pinPanel(_ *exec.Cmd)            {}
