//go:build windows

package main

import (
 "shifrus/internal/browser"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Win32 NOTIFYICONDATAW and MSG. Pointers are HWND/HICON values, never Go references.
type trayIcon struct {
	size               uint32
	hwnd               uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, mask        uint32
	info               [256]uint16
	timeout            uint32
	title              [64]uint16
	infoFlags          uint32
	guid               [16]byte
	balloon            uintptr
}
type trayMessage struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

const (
	trayClick = 0x8001
	trayQuit  = 0x8002
)

func startTray(show func()) func() {
	ready := make(chan uintptr, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		shell := browser.SystemDLL("shell32.dll")
		notify := shell.NewProc("Shell_NotifyIconW")
		// A hidden top-level STATIC receives TaskbarCreated after Explorer restarts.
		class, _ := syscall.UTF16PtrFromString("STATIC")
		hwnd, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, 0, 0)
		if hwnd == 0 {
			ready <- 0
			return
		}
		defer user32.NewProc("DestroyWindow").Call(hwnd)
		event, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		taskbar, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(event)))
		var icon uintptr
		if exe, err := os.Executable(); err == nil {
			ptr, _ := syscall.UTF16PtrFromString(exe)
			shell.NewProc("ExtractIconExW").Call(uintptr(unsafe.Pointer(ptr)), 0, 0, uintptr(unsafe.Pointer(&icon)), 1)
		}
		if icon != 0 {
			defer user32.NewProc("DestroyIcon").Call(icon)
		} else {
			icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
		}
		data := trayIcon{hwnd: hwnd, id: 1, flags: 7, message: trayClick, icon: icon}
		data.size = uint32(unsafe.Sizeof(data))
		copy(data.tip[:], syscall.StringToUTF16("Shifrus"))
		publish := func(action uintptr) { notify.Call(action, uintptr(unsafe.Pointer(&data))) }
		publish(0)
		defer publish(2)
		get := user32.NewProc("GetMessageW")
		dispatch := user32.NewProc("DispatchMessageW")
		ready <- hwnd
		for {
			var msg trayMessage
			ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ok) <= 0 || msg.message == trayQuit {
				return
			}
			if taskbar != 0 && uintptr(msg.message) == taskbar {
				publish(0)
				continue
			}
			if msg.message == trayClick && msg.hwnd == hwnd && msg.wParam == 1 {
				switch msg.lParam {
				case 0x0202, 0x0205, 0x0400, 0x0401: // left/right release or keyboard activation
					show()
				}
				continue
			}
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	hwnd := <-ready
	return func() {
		if hwnd != 0 {
			if sent, _, _ := user32.NewProc("PostMessageW").Call(hwnd, trayQuit, 0, 0); sent == 0 {
				return
			}
		}
		<-done
	}
}
