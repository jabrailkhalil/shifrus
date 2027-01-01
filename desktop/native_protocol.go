package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"shifrus/internal/routes"
)

const firefoxPulse = 15 * time.Second

type firefoxMode struct {
	Enabled bool `json:"enabled"`
	Claude  bool `json:"claude"`
	Quit    bool `json:"quit,omitempty"`
	Removed bool `json:"removed,omitempty"`
}

type firefoxAck struct {
	State  string
	Claude string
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

// Both native hosts share the same framing, validation and watchdog.
// Empty acknowledgements release a profile when the requested mode changes.
func serveNative(in io.Reader, out io.Writer, mode func() (firefoxMode, bool), poll, pulse time.Duration, parentPath func() string, acknowledge func(firefoxAck)) {
	defer acknowledge(firefoxAck{})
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
				parent := parentPath()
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
			acknowledge(ack)
			last = time.Now()
		case now := <-check.C:
			next, registered := mode()
			if !registered || now.Sub(last) > pulse*3 {
				// Let the extension release only its own settings before disconnecting.
				if writeFirefoxMode(out, firefoxMode{Quit: !registered && next.Quit, Removed: !registered && next.Removed}) == nil {
					select {
					case <-replies:
					case <-time.After(1500 * time.Millisecond):
					}
				}
				return
			}
			if next != wanted || now.Sub(sent) >= pulse {
				if next != wanted {
					acknowledge(firefoxAck{})
				}
				if writeFirefoxMode(out, next) != nil {
					return
				}
				sent, wanted = now, next
			}
		}
	}
}

type firefoxManifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Path        string   `json:"path"`
	Allowed     []string `json:"allowed_extensions"`
}

func firefoxBytes(exe string) []byte {
	data, _ := json.Marshal(firefoxManifest{firefoxHostName, "Shifrus Firefox bridge", "stdio", exe, []string{firefoxExtension}})
	return data
}

type firefoxStatus struct {
	Registered bool   `json:"registered"`
	Connected  bool   `json:"connected"`
	State      string `json:"state"`
	Claude     string `json:"claude"`
	Stale      bool   `json:"stale,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Local unpacked builds use a separate fixed extension identity.
var chromiumID = "bllofjgnkodcglcldieibopcniglngma"

func chromiumOrigin() string { return "chrome-extension://" + chromiumID + "/" }

func nativeManifest(family, exe string) []byte {
	if family == "firefox" {
		return firefoxBytes(exe)
	}
	data, _ := json.Marshal(map[string]any{"name": firefoxHostName, "type": "stdio", "description": "Shifrus " + family + " bridge", "path": exe, "allowed_origins": []string{chromiumOrigin()}})
	return data
}

func serveBridgeAction(w http.ResponseWriter, r *http.Request, actionFunc func(string) firefoxStatus) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	action := firefoxField(http.MaxBytesReader(w, r.Body, 128), "action")
	if action != "register" && action != "remove" && action != "status" {
		writeJSON(w, 400, firefoxStatus{Error: "invalid"})
		return
	}
	result := actionFunc(action)
	code := 200
	if result.Error != "" {
		code = 409
	}
	writeJSON(w, code, result)
}
