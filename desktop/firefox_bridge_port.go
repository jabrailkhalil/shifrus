//go:build windows || darwin

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"shifrus/internal/routes"
)

const firefoxPulse = 15 * time.Second

func beginFirefoxSession() func() { return newFirefoxBridge().beginSession() }

type firefoxMode struct {
	Enabled bool `json:"enabled"`
	Claude  bool `json:"claude"`
	Quit    bool `json:"quit,omitempty"`
}

type firefoxAck struct {
	State  string
	Claude string
}

func (b *firefoxBridge) acknowledged() firefoxAck {
	ack, _ := b.profileStatus()
	return ack
}

func (a *firefoxAck) merge(next firefoxAck) {
	if a.State == "" {
		*a = next
		return
	}
	if a.State != next.State {
		a.State = "blocked"
	}
	if a.Claude != next.Claude {
		a.Claude = "blocked"
	}
}

// Firefox supplies the full manifest path and the add-on ID, in that order.
// Consume even malformed native invocations without starting the app or
// touching its single-instance lock.
func firefoxNativeEntry(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	b := newFirefoxBridge()
	if len(args) != 2 || args[1] != firefoxExtension || !sameFirefoxPath(args[0], b.manifest) ||
		!isFirefoxProcess(firefoxParentPath()) ||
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

func (b *firefoxBridge) waitForRelease() {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !b.action("status").Connected {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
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

func (a firefoxAck) key() string {
	if a.Claude == "" {
		return a.State
	}
	return a.State + "." + a.Claude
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
	if !ok || len(id) != 16 || !routes.ValidDomain(host) || strings.Trim(host, "0123456789.") == "" {
		return firefoxAck{}, clockQuery{}
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return firefoxAck{}, clockQuery{}
		}
	}
	return firefoxAck{}, clockQuery{id, host}
}

// Do not return an opaque route identifier when no comparison is possible.
// Neither the domain nor any local process or profile name leaves the host.
func firefoxClockReply(id string, report routes.Report) clockReply {
	status, mask, stamp := report.ClockPlan()
	if mask == 0 {
		stamp = 0
	}
	return clockReply{id, status, mask, strconv.FormatUint(stamp, 16)}
}

func (b *firefoxBridge) servePort(in io.Reader, out io.Writer, mode func() (firefoxMode, bool), poll, pulse time.Duration) {
	wanted, ok := mode()
	if !ok || writeFirefoxMode(out, wanted) != nil {
		return
	}
	replies := make(chan firefoxAck)
	clocks := make(chan clockQuery)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(replies)
		for {
			ack, query := readFirefoxPacket(in)
			if query.id != "" {
				select {
				case clocks <- query:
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
	var release func()
	hold := func(next func()) {
		if release != nil {
			release()
		}
		release = next
	}
	defer hold(nil)
	// A second native host that has not confirmed the settings must not
	// inherit another profile's positive status. No profile ID is needed.
	var confirmed firefoxAck
	pending := func() {
		confirmed = firefoxAck{}
		hold(b.retainAck("pending"))
	}
	pending()
	awaiting := true
	check := time.NewTicker(poll)
	defer check.Stop()
	sent := time.Now()
	last := sent
	for {
		select {
		case query := <-clocks:
			// A clock check never confirms the shield or renews its ACK.
			// Recheck the session before inspecting local routing rules.
			plan := clockReply{Clock: query.id, Status: "unknown", Stamp: "0"}
			if current, live := mode(); live && current == wanted && confirmed.State != "" {
				if parent := firefoxParentPath(); isFirefoxProcess(parent) {
					report := routes.CheckClock(query.host, parent)
					if current, live := mode(); live && current == wanted {
						plan = firefoxClockReply(query.id, report)
					}
				}
			}
			if writeFirefoxFrame(out, plan) != nil {
				return
			}
		case ack, ok := <-replies:
			if !ok {
				return
			}
			// There is one ACK per request. A duplicate cannot refresh the
			// heartbeat, and a conflicting reply revokes a previous success.
			if !awaiting {
				if ack != confirmed && confirmed.State != "" {
					pending()
				}
				continue
			}
			current, live := mode()
			if !live || current != wanted ||
				ack.State != "blocked" && (ack.State == "on") != wanted.Enabled ||
				ack.Claude != "" && ack.Claude != "blocked" && (ack.Claude == "on") != wanted.Claude {
				pending()
				continue
			}
			hold(b.retainAck(ack.key()))
			confirmed, awaiting = ack, false
			last = time.Now()
		case now := <-check.C:
			next, registered := mode()
			if !registered || now.Sub(last) > pulse*3 {
				hold(nil)
				// Let the extension release only its own settings before disconnecting.
				if writeFirefoxMode(out, firefoxMode{Quit: !registered && next.Quit}) == nil {
					select {
					case <-replies:
					case <-time.After(1500 * time.Millisecond):
					}
				}
				return
			}
			// Give Firefox time to read its own setting, but do not continue
			// reporting protection for three pulses when verification stalls.
			if awaiting && confirmed.State != "" && now.Sub(sent) >= min(3*time.Second, pulse/2) {
				pending()
			}
			if next != wanted || now.Sub(sent) >= pulse {
				if next != wanted {
					pending()
				}
				if writeFirefoxMode(out, next) != nil {
					return
				}
				sent, wanted, awaiting = now, next, true
			}
		}
	}
}
