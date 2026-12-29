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
	"sync"
	"syscall"
	"time"
	"unsafe"

	"shifrus/internal/browser"
	"shifrus/internal/routes"
)

const firefoxPulse = 15 * time.Second

type firefoxMode struct {
	Enabled bool `json:"enabled"`
	Claude  bool `json:"claude"`
	Quit    bool `json:"quit,omitempty"`
}

type firefoxAck struct {
	State  string
	Claude string
}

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
	scope := shieldDigest([]byte(strings.ToLower(b.manifest + "|" + b.exe)))[:24]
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

// The dashboard accepts a single string property, including exact spelling.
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

// A legacy state-only response confirms cookies, never site rules. Keep
// the same 128-byte bound and reject duplicates, guessed keys and commands.
func readFirefoxAck(r io.Reader) firefoxAck {
	var n uint32
	if binary.Read(r, binary.LittleEndian, &n) != nil || n == 0 || n > 128 {
		return firefoxAck{}
	}
	var raw [128]byte
	if _, e := io.ReadFull(r, raw[:n]); e != nil {
		return firefoxAck{}
	}
	d := json.NewDecoder(bytes.NewReader(raw[:n]))
	if token, e := d.Token(); e != nil || token != json.Delim('{') {
		return firefoxAck{}
	}
	var reply firefoxAck
	for d.More() {
		key, e := d.Token()
		var value string
		if e != nil || d.Decode(&value) != nil || (value != "on" && value != "off" && value != "blocked") {
			return firefoxAck{}
		}
		switch {
		case key == "state" && reply.State == "":
			reply.State = value
		case key == "claude" && reply.Claude == "":
			reply.Claude = value
		default:
			return firefoxAck{}
		}
	}
	if token, e := d.Token(); e != nil || token != json.Delim('}') || reply.State == "" {
		return firefoxAck{}
	}
	if _, e := d.Token(); e != io.EOF {
		return firefoxAck{}
	}
	return reply
}

func writeFirefoxMode(w io.Writer, mode firefoxMode) error {
	return writeFirefoxFrame(w, mode)
}

func writeFirefoxFrame(w io.Writer, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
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

// Only a user-selected clock sends a bare DNS name over the local pipe.
// It is never put into the heartbeat, a log, a file or a network request.
type clockQuery struct{ id, host string }
type clockReply struct {
	Clock  string `json:"clock"`
	Status string `json:"status"`
	Mask   int    `json:"mask"`
	Stamp  string `json:"stamp"`
}

func readFirefoxPacket(r io.Reader) (firefoxAck, clockQuery) {
	var frame [324]byte
	if _, err := io.ReadFull(r, frame[:4]); err != nil {
		return firefoxAck{}, clockQuery{}
	}
	n := binary.LittleEndian.Uint32(frame[:4])
	if n == 0 || n > 320 {
		return firefoxAck{}, clockQuery{}
	}
	if _, err := io.ReadFull(r, frame[4:4+n]); err != nil {
		return firefoxAck{}, clockQuery{}
	}
	if n <= 128 {
		if ack := readFirefoxAck(bytes.NewReader(frame[:4+n])); ack.State != "" {
			return ack, clockQuery{}
		}
	}
	val := firefoxField(bytes.NewReader(frame[4:4+n]), "clock")
	id, host, ok := strings.Cut(val, ":")
	if !ok || len(id) != 16 || !routes.ValidDomain(host) {
		return firefoxAck{}, clockQuery{}
	}
	if _, err := strconv.ParseUint(id, 16, 64); err != nil {
		return firefoxAck{}, clockQuery{}
	}
	return firefoxAck{}, clockQuery{id, host}
}

func (b *firefoxBridge) servePort(in io.Reader, out io.Writer, mode func() (firefoxMode, bool), poll, pulse time.Duration) {
	wanted, ok := mode()
	if !ok || writeFirefoxMode(out, wanted) != nil {
		return
	}
	replies := make(chan firefoxAck)
	clocks := make(chan clockReply)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(replies)
		for {
			ack, query := readFirefoxPacket(in)
			if query.id != "" {
				// Process rules must describe the parent browser, not Shifrus.
				parent := connectionOwner(uint32(os.Getppid()))
				status, mask, stamp := routes.CheckClock(query.host, parent).ClockPlan()
				select {
				case clocks <- clockReply{query.id, status, mask, strconv.FormatUint(stamp, 16)}:
				case <-done:
					return
				}
				continue
			}
			if ack.State == "" {
				return
			}
			select {
			case replies <- ack:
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
		case plan := <-clocks:
			// A clock check cannot renew an expired protection ACK.
			if writeFirefoxFrame(out, plan) != nil {
				return
			}
		case ack, ok := <-replies:
			if !ok {
				return
			}
			if ack.State != "blocked" && (ack.State == "on") != wanted.Enabled ||
				ack.Claude != "" && ack.Claude != "blocked" && (ack.Claude == "on") != wanted.Claude {
				continue
			}
			hold(b.retain(ack.key()))
			last = time.Now()
		case now := <-check.C:
			next, registered := mode()
			if !registered || now.Sub(last) > pulse*3 {
				// Let the extension release only its own settings before disconnecting.
				if writeFirefoxMode(out, firefoxMode{Quit: !registered && next.Quit}) == nil {
					select {
					case <-replies:
					case <-time.After(1500 * time.Millisecond):
					}
				}
				return
			}
			if next != wanted || now.Sub(sent) >= pulse {
				if next != wanted {
					hold(0)
				}
				if writeFirefoxMode(out, next) != nil {
					return
				}
				sent, wanted = now, next
			}
		}
	}
}
