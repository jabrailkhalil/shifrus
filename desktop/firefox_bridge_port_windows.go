package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
)

// An old registration or an old saved mode cannot keep a native host alive
// after exit. The handle is scoped to this user session and this executable.
func (b *firefoxBridge) sessionName() *uint16 {
	scope := shieldDigest([]byte(strings.ToLower(b.manifest + "|" + b.exe)))[:24]
	return syscall.StringToUTF16Ptr("Local\\Shifrus.Panel." + scope)
}

func (b *firefoxBridge) beginSession() func() {
	name := b.sessionName()
	handle, _, _ := createFirefoxEvent.Call(0, 1, 1, uintptr(unsafe.Pointer(name)))
	return sync.OnceFunc(func() {
		if handle != 0 {
			syscall.CloseHandle(syscall.Handle(handle))
		}
	})
}

func (b *firefoxBridge) sessionOpen() bool {
	name := b.sessionName()
	handle, _, _ := openFirefoxEvent.Call(syscall.SYNCHRONIZE, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return false
	}
	syscall.CloseHandle(syscall.Handle(handle))
	return true
}

func firefoxPipes() bool {
	for _, file := range []*os.File{os.Stdin, os.Stdout} {
		if file == nil {
			return false
		}
		kind, err := syscall.GetFileType(syscall.Handle(file.Fd()))
		if err != nil || kind != syscall.FILE_TYPE_PIPE {
			return false
		}
	}
	return true
}

var (
	firefoxKernel      = browser.SystemDLL("kernel32.dll")
	createFirefoxEvent = firefoxKernel.NewProc("CreateEventW")
	openFirefoxEvent   = firefoxKernel.NewProc("OpenEventW")
)

// Presence of a live kernel handle is the acknowledgement. The host writes
// no cookies, URLs, session logs or status files. Shared names let multiple
// profiles acknowledge independently. Windows closes handles even on a crash.
// Rotating the name also expires an unresponsive host after missed heartbeats.
func (b *firefoxBridge) eventPrefix() string {
	scope := shieldDigest([]byte(strings.ToLower(b.manifest+"|"+b.exe) + "|" + strconv.FormatInt(b.generation, 10)))[:24]
	return `Local\Shifrus.Firefox.` + scope + "."
}

func firefoxEpoch() int64 {
	return time.Now().Unix() / int64(firefoxPulse/time.Second)
}

func (b *firefoxBridge) retain(state string) syscall.Handle {
	name := syscall.StringToUTF16Ptr(b.eventPrefix() + strconv.FormatInt(firefoxEpoch(), 10) + "." + state)
	h, _, _ := createFirefoxEvent.Call(0, 1, 1, uintptr(unsafe.Pointer(name)))
	return syscall.Handle(h)
}

// Each profile retains a single atomic pair. If several profiles disagree,
// only the affected component is marked blocked, not its sibling.
func (b *firefoxBridge) profileStatus() (firefoxAck, bool) {
	var result firefoxAck
	mixed := false
	prefix, epoch := b.eventPrefix(), firefoxEpoch()
	var intervals [3]string
	for i := range intervals {
		intervals[i] = prefix + strconv.FormatInt(epoch-int64(i), 10) + "."
	}
	for _, state := range []string{"blocked", "on", "off"} {
		for _, claude := range []string{"", "blocked", "on", "off"} {
			ack := firefoxAck{State: state, Claude: claude}
			for _, interval := range intervals {
				name := syscall.StringToUTF16Ptr(interval + ack.key())
				h, _, _ := openFirefoxEvent.Call(syscall.SYNCHRONIZE, 0, uintptr(unsafe.Pointer(name)))
				if h == 0 {
					continue
				}
				syscall.CloseHandle(syscall.Handle(h))
				// There is one probe per distinct pair, regardless of how
				// many Firefox profiles currently hold that same pair.
				mixed = result.State != ""
				result.merge(ack)
				break
			}
		}
	}
	if result.State != "" {
		for _, interval := range intervals {
			name := syscall.StringToUTF16Ptr(interval + "pending")
			h, _, _ := openFirefoxEvent.Call(syscall.SYNCHRONIZE, 0, uintptr(unsafe.Pointer(name)))
			if h != 0 {
				syscall.CloseHandle(syscall.Handle(h))
				return firefoxAck{}, true
			}
		}
	}
	return result, mixed
}

func sameFirefoxPath(a, b string) bool { return strings.EqualFold(a, b) }

func firefoxParentPath() string { return connectionOwner(uint32(os.Getppid())) }

func isFirefoxProcess(path string) bool { return strings.EqualFold(filepath.Base(path), "firefox.exe") }

func (b *firefoxBridge) retainAck(state string) func() {
	h := b.retain(state)
	if h == 0 {
		return nil
	}
	return func() { syscall.CloseHandle(h) }
}
