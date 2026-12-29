package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
)

const firefoxPulse = 15 * time.Second

// Firefox supplies the full manifest path and the add-on ID, in that order.
// Consume even malformed native invocations without starting the app or
// touching its single-instance lock.
func firefoxNativeEntry(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	b := newFirefoxBridge()
	if len(args) != 2 || args[1] != firefoxExtension || !strings.EqualFold(args[0], b.manifest) ||
		!strings.EqualFold(filepath.Base(connectionOwner(uint32(os.Getppid()))), "firefox.exe") ||
		!firefoxPipes() || !b.current() {
		return true
	}
	settings := newControls()
	b.generation = b.manifestGeneration()
	if b.generation == 0 {
		return true
	}
	b.servePort(os.Stdin, os.Stdout, func() (bool, bool) {
		if !b.current() || b.manifestGeneration() != b.generation {
			return false, false
		}
		h, e := settings.load()
		if e != nil {
			return false, false
		}
		return firefoxProtectionEnabled(h), true
	}, time.Second, firefoxPulse)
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

// Require one string property, including exact spelling. Reject duplicate
// keys, additional fields, trailing objects and commands from the add-on.
func firefoxField(r io.Reader, name string) string {
	d := json.NewDecoder(r)
	if token, e := d.Token(); e != nil || token != json.Delim('{') {
		return ""
	}
	if key, e := d.Token(); e != nil || key != name {
		return ""
	}
	var value string
	if d.Decode(&value) != nil {
		return ""
	}
	if token, e := d.Token(); e != nil || token != json.Delim('}') {
		return ""
	}
	if _, e := d.Token(); e != io.EOF {
		return ""
	}
	return value
}
func readFirefoxAck(r io.Reader) string {
	var n uint32
	if binary.Read(r, binary.LittleEndian, &n) != nil || n == 0 || n > 128 {
		return ""
	}
	var raw [128]byte
	if _, e := io.ReadFull(r, raw[:n]); e != nil {
		return ""
	}
	value := firefoxField(bytes.NewReader(raw[:n]), "state")
	switch value {
	case "on", "off", "blocked":
		return value
	}
	return ""
}
func writeFirefoxMode(w io.Writer, enabled bool) error {
	data := `{"enabled":false}`
	if enabled {
		data = `{"enabled":true}`
	}
	frame := make([]byte, 4+len(data))
	binary.LittleEndian.PutUint32(frame, uint32(len(data)))
	copy(frame[4:], data)
	n, e := w.Write(frame)
	if e == nil && n != len(frame) {
		return io.ErrShortWrite
	}
	return e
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
func (b *firefoxBridge) eventName(state string, age int64) *uint16 {
	scope := shieldDigest([]byte(strings.ToLower(b.manifest+"|"+b.exe) + "|" + strconv.FormatInt(b.generation, 10)))[:24]
	epoch := time.Now().Unix()/int64(firefoxPulse/time.Second) - age
	return syscall.StringToUTF16Ptr(`Local\Shifrus.Firefox.` + scope + "." + strconv.FormatInt(epoch, 10) + "." + state)
}
func (b *firefoxBridge) retain(state string) syscall.Handle {
	h, _, _ := createFirefoxEvent.Call(0, 1, 1, uintptr(unsafe.Pointer(b.eventName(state, 0))))
	return syscall.Handle(h)
}
func (b *firefoxBridge) acknowledged() string {
	result := ""
	for _, state := range []string{"blocked", "on", "off"} {
		for age := int64(0); age <= 2; age++ {
			h, _, _ := openFirefoxEvent.Call(syscall.SYNCHRONIZE, 0, uintptr(unsafe.Pointer(b.eventName(state, age))))
			if h == 0 {
				continue
			}
			syscall.CloseHandle(syscall.Handle(h))
			if state == "blocked" || result != "" {
				return "blocked"
			}
			result = state
			break
		}
	}
	return result
}

func (b *firefoxBridge) servePort(in io.Reader, out io.Writer, mode func() (bool, bool), poll, pulse time.Duration) {
	enabled, ok := mode()
	if !ok || writeFirefoxMode(out, enabled) != nil {
		return
	}
	replies := make(chan string)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(replies)
		for {
			state := readFirefoxAck(in)
			if state == "" {
				return
			}
			select {
			case replies <- state:
			case <-done:
				return
			}
		}
	}()
	var marker syscall.Handle
	hold := func(next syscall.Handle) {
		if marker != 0 {
			syscall.CloseHandle(marker)
		}
		marker = next
	}
	defer hold(0)
	check := time.NewTicker(poll)
	defer check.Stop()
	sent := time.Now()
	last := sent
	for {
		select {
		case state, ok := <-replies:
			if !ok {
				return
			}
			if state != "blocked" && (state == "on") != enabled {
				continue
			}
			hold(b.retain(state))
			last = time.Now()
		case now := <-check.C:
			next, registered := mode()
			if !registered || now.Sub(last) > pulse*3 {
				hold(0)
				// Let the extension release only its own settings before disconnecting.
				if writeFirefoxMode(out, false) == nil {
					select {
					case <-replies:
					case <-time.After(1500 * time.Millisecond):
					}
				}
				return
			}
			if next != enabled || now.Sub(sent) >= pulse {
				if next != enabled {
					hold(0)
				}
				if writeFirefoxMode(out, next) != nil {
					return
				}
				sent, enabled = now, next
			}
		}
	}
}
