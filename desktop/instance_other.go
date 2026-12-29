//go:build !windows && (!darwin || !cgo)

package main

import "os/exec"

func claimUI() (func(), error) {
	if preflightUI() {
		return nil, nil
	}
	return func() {}, nil
}

func restoreUI(_ *exec.Cmd, _ int, _ bool) bool { return false }

func panelWindow(_ *exec.Cmd) uintptr { return 0 }
func pinPanel(_ *exec.Cmd)            {}
func startTray(_, _ func()) func()    { return func() {} }
func trayAvailable() bool             { return false }
