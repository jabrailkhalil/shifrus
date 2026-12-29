package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var marker, listener string

func main() {
	// Do not access the user's clipboard. Verify the job limits instead.
	var ui uint32
	ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("QueryInformationJobObject").Call(0, 4, uintptr(unsafe.Pointer(&ui)), 4, 0)
	if ok == 0 || ui&6 != 6 {
		os.Exit(48)
	}
	// A hidden window tests GUI availability without taking desktop focus.
	runtime.LockOSThread()
	class, _ := syscall.UTF16PtrFromString("Static")
	user := syscall.NewLazyDLL("user32.dll")
	hwnd, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 160, 40, 0, 0, 0, 0)
	if hwnd == 0 {
		os.Exit(49)
	}
	user.NewProc("DestroyWindow").Call(hwnd)
	runtime.UnlockOSThread()
	if os.Getenv("SHIFRUS_PRIVATE_TEST_CANARY") != "" {
		os.Exit(41)
	}
	if f, err := os.Open(marker); err == nil {
		f.Close()
		os.Exit(42)
	} else if !os.IsPermission(err) {
		os.Exit(43)
	}
	// Keep the session observable when local policy rejects connections immediately.
	time.Sleep(250 * time.Millisecond)
	if c, err := net.DialTimeout("tcp", listener, 2*time.Second); err == nil {
		c.Close()
		os.Exit(44)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(46)
	}
	if !strings.EqualFold(filepath.Join(filepath.Dir(filepath.Dir(exe)), "Temp"), os.TempDir()) {
		os.Exit(47)
	}
	if err := os.WriteFile(filepath.Join(os.TempDir(), "tempcheck.txt"), []byte("ok"), 0600); err != nil {
		os.Exit(45)
	}
}
