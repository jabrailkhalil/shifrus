//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
)

// Hold a per-profile handle until shutdown. Two starts can otherwise both
// check instance.json before either process has published its local URL.
func claimUI() (func(), error) {
	dir := browser.DataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(filepath.Join(dir, "ui.lock"))
	if err != nil {
		return nil, err
	}

	const sharingViolation syscall.Errno = 32
	deadline := time.Now().Add(6 * time.Second)
	for {
		handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
			syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			release := func() { _ = syscall.CloseHandle(handle) }
			// A running older version may have an instance file but no lock.
			if preflightUI() {
				release()
				return nil, nil
			}
			return release, nil
		}
		if err != sharingViolation {
			return nil, fmt.Errorf("lock UI: %w", err)
		}
		if preflightUI() {
			return nil, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the running instance is still starting or shutting down")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

var (
	user32              = browser.SystemDLL("user32.dll")
	findWindowEx        = user32.NewProc("FindWindowExW")
	windowPID           = user32.NewProc("GetWindowThreadProcessId")
	isWindowVisible     = user32.NewProc("IsWindowVisible")
	isIconic            = user32.NewProc("IsIconic")
	showWindowAsync     = user32.NewProc("ShowWindowAsync")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
	panelOwner          = user32.NewProc("GetWindow")
	panelStyle          = user32.NewProc("GetWindowLongW")
	positionPanel       = user32.NewProc("SetWindowPos")
)

// Only touch a top-level window belonging to our own app-mode browser.
// Windows may decline the foreground request. Never open a duplicate in
// response or try to force keyboard focus away from the user's current app.
func panelWindow(cmd *exec.Cmd) uintptr {
	if hwnd := nativePanelWindow(); hwnd != 0 {
		return hwnd
	}
	if cmd == nil || cmd.Process == nil {
		return 0
	}
	// The same process owns visible IME and input-indicator windows.
	className := "Chrome_WidgetWin_1"
	if strings.EqualFold(filepath.Base(cmd.Path), "firefox.exe") {
		className = "MozillaWindowClass"
	}
	class, _ := syscall.UTF16PtrFromString(className)
	var hwnd uintptr
	for {
		hwnd, _, _ = findWindowEx.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			break
		}
		var pid uint32
		windowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != uint32(cmd.Process.Pid) {
			continue
		}
		if visible, _, _ := isWindowVisible.Call(hwnd); visible == 0 {
			continue
		}
		if owner, _, _ := panelOwner.Call(hwnd, 4 /* GW_OWNER */); owner != 0 {
			continue
		}
		return hwnd
	}
	return 0
}

// Do not steal focus or bring back a minimized window. Chromium can recreate
// the app HWND, so re-check on the regular UI heartbeat, not on a busy loop.
func pinPanel(cmd *exec.Cmd) {
	hwnd := panelWindow(cmd)
	if hwnd == 0 {
		return
	}
	if minimized, _, _ := isIconic.Call(hwnd); minimized != 0 {
		return
	}
	const exStyle = ^uintptr(19) // GWL_EXSTYLE = -20
	style, _, _ := panelStyle.Call(hwnd, exStyle)
	if style&0x8 != 0 { // WS_EX_TOPMOST
		return
	}
	const noMoveSizeActivate = 0x0002 | 0x0001 | 0x0010 | 0x0200 | 0x4000
	positionPanel.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, noMoveSizeActivate)
}

func restoreUI(cmd *exec.Cmd, clients int, opening bool) bool {
	if postToPanel(panelRestore) {
		return true
	}
	if hwnd := panelWindow(cmd); hwnd != 0 {
		if minimized, _, _ := isIconic.Call(hwnd); minimized != 0 {
			const swRestore = 9
			showWindowAsync.Call(hwnd, swRestore)
		}
		pinPanel(cmd)
		setForegroundWindow.Call(hwnd)
		return true
	}

	// Suppress duplicate clicks during startup, but allow reopening after the
	// last window closed even when Chromium kept a background process alive.
	return clients > 0 || opening
}
