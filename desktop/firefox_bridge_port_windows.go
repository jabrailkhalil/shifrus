package main

import (
	"io"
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

func nativeCaller(parent string, args []string) *firefoxBridge {
	if len(args) != 2 {
		return nil
	}
	switch strings.ToLower(filepath.Base(parent)) {
	case "firefox.exe":
		b := newFirefoxBridge()
		if args[1] == firefoxExtension && strings.EqualFold(args[0], b.manifest) {
			return b
		}
	case "chrome.exe", "msedge.exe":
		window, ok := strings.CutPrefix(args[1], "--parent-window=")
		if _, err := strconv.ParseUint(window, 10, 64); !ok || err != nil || args[0] != chromiumOrigin() {
			return nil
		}
		if strings.EqualFold(filepath.Base(parent), "msedge.exe") {
			return newChromiumBridge("edge")
		}
		return newChromiumBridge("chrome")
	}
	return nil
}

// Consume even malformed native invocations without starting the app or
// touching its single-instance lock.
func firefoxNativeEntry(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	b := nativeCaller(connectionOwner(uint32(os.Getppid())), args)
	if b == nil || !firefoxPipes() || !b.current() {
		return true
	}
	settings := newControls()
	b.generation = b.manifestGeneration()
	if b.generation == 0 || !b.sessionOpen() {
		return true
	}
	b.servePort(os.Stdin, os.Stdout, func() (firefoxMode, bool) {
		if !b.sessionOpen() {
			return firefoxMode{Quit: true}, false
		}
		if !b.current() || b.manifestGeneration() != b.generation {
			return firefoxMode{}, false
		}
		h, e := settings.load()
		if e != nil {
			return firefoxMode{}, false
		}
		return firefoxProtectionMode(h), true
	}, time.Second, firefoxPulse)
	return true
}

// An old registration or an old saved mode cannot keep a native host alive
// after exit. The handle is scoped to this user session and this executable.
func (b *firefoxBridge) sessionName() *uint16 {
	scope := shieldDigest([]byte(strings.ToLower(b.exe)))[:24]
	return syscall.StringToUTF16Ptr("Local\\Shifrus.Panel." + scope)
}

func beginFirefoxSession() func() {
	name := newFirefoxBridge().sessionName()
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

func (b *firefoxBridge) waitForRelease() {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !b.action("status").Connected {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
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

func (a firefoxAck) key() string {
	if a.Claude == "" {
		return a.State
	}
	return a.State + "." + a.Claude
}

// Each profile retains a single atomic pair. If several profiles disagree,
// only the affected component is marked blocked, not its sibling.
func (b *firefoxBridge) acknowledged() firefoxAck {
	var result firefoxAck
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
				if result.State == "" {
					result = ack
				} else {
					if result.State != state {
						result.State = "blocked"
					}
					if result.Claude != claude {
						result.Claude = "blocked"
					}
				}
				break
			}
		}
	}
	return result
}

func (b *firefoxBridge) servePort(in io.Reader, out io.Writer, mode func() (firefoxMode, bool), poll, pulse time.Duration) {
	var marker syscall.Handle
	hold := func(next syscall.Handle) {
		if marker != 0 {
			syscall.CloseHandle(marker)
		}
		marker = next
	}

	serveNative(in, out, mode, poll, pulse, func() string { return connectionOwner(uint32(os.Getppid())) }, func(ack firefoxAck) {
		if ack.State == "" {
			hold(0)
		} else {
			hold(b.retain(ack.key()))
		}
	})
}
