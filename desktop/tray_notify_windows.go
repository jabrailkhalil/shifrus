package main

import (
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

var (
	shellNotifyIcon = browser.SystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayClassName   = syscall.StringToUTF16Ptr("Shell_TrayWnd")
)

// A separate desktop may have no Explorer at all. Never assume that the
// shell on another desktop can serve as a way back into this instance.
func trayDesktop() uintptr {
	hwnd, _, _ := findWindowEx.Call(0, 0, uintptr(unsafe.Pointer(trayClassName)), 0)
	return hwnd
}

func trayNotify(action uintptr, data *trayIcon) bool {
	ok, _, _ := shellNotifyIcon.Call(action, uintptr(unsafe.Pointer(data)))
	return ok != 0
}
