package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"shifrus/internal/browser"
)

type privacyTools struct {
	mu          sync.Mutex
	ctx         context.Context
	picker      func(bool) (string, error)
	ticket      string
	fingerprint [32]byte
	stop        context.CancelFunc
	runID       string
	selected    os.FileInfo
	path        string
	deadline    time.Time
	choiceTimer *time.Timer
	phase       string
	done        chan struct{}
}

type isolationReply struct {
	Phase  string `json:"phase"`
	Name   string `json:"name,omitempty"`
	Ticket string `json:"ticket,omitempty"`
}

// Only legacy installations need a hosts read. The native messaging host
// uses the same read-only migration as the panel and sends no domain names.
func firefoxProtectionMode(h changeHistory) firefoxMode {
	if h.Mode == "" {
		s := protectionState{history: h}
		s.file, s.readErr = readSystemShield()
		s.inspectFilter()
		h = s.history
	}
	return firefoxMode{Enabled: h.browserProtection(), Claude: h.claudeProtection()}
}

func registerPrivacyTools(ctx context.Context, mux *http.ServeMux, app *appState) func() {
	ctx, cancel := context.WithCancel(ctx)
	tools := &privacyTools{phase: "idle", ctx: ctx, picker: func(ru bool) (string, error) {
		app.mu.RLock()
		panel := app.uiCmd
		app.mu.RUnlock()
		return browser.PickPortable(panelWindow(panel), ru)
	}}
	mux.HandleFunc("/api/privacy/isolate", tools.serveIsolation)
	mux.HandleFunc("/api/privacy/activity", serveActivity)
	settings := newControls()
	shield := &shieldService{read: readSystemShield, apply: requestSystemShield, controls: settings}
	gate := &exitGate{}
	review := newFileReview(func(ru bool) (string, error) {
		app.mu.RLock()
		panel := app.uiCmd
		app.mu.RUnlock()
		return browser.PickReviewFile(panelWindow(panel), ru)
	})
	mux.Handle("/api/privacy/review", review)
	mux.Handle("/api/privacy/observe", review.monitor)
	workersDone := make(chan struct{})
	go func() { defer close(workersDone); review.monitor.run(ctx) }()
	login := loginForCurrentUser()
	if app.basicAvailable && !app.startInTray {
		login.run("first")
	}
	mux.Handle("/api/login", gate.guard(login))
	basic := &basicProtection{settings, shield}
	firefox := newFirefoxBridge()
	mux.Handle("/api/firefox", gate.guard(firefox))
	chrome, edge := newChromiumBridge("chrome"), newChromiumBridge("edge")
	mux.Handle("/api/chrome", gate.guard(chrome))
	mux.Handle("/api/edge", gate.guard(edge))
	mux.Handle("/api/setup", gate.guard(http.HandlerFunc(app.openSetup)))
	mux.Handle("/api/privacy/controls", gate.guard(settings))
	mux.Handle("/api/privacy/shield", gate.guard(shield))
	mux.Handle("/api/privacy/audit", gate.guard(http.HandlerFunc(shield.audit)))
	mux.Handle("/api/privacy/basic", gate.guard(basic))
	var workers sync.WaitGroup
	if app.basicAvailable {
		keeper := &filterKeeper{gate: gate, basic: basic, write: func(revision, mask string) error {
			// Never invoke the UAC helper from the tray timer.
			return rewriteHosts(systemHosts(), revision, mask)
		}}
		workers.Go(func() { keeper.run(ctx) })
	}
	stopBrowser := beginFirefoxSession()
	app.quitProtection = func(ctx context.Context) bool {
		if !gate.finish(ctx, basic, confirmExitFailure) {
			return false
		}
		stopBrowser()
		var release sync.WaitGroup
		for _, bridge := range []*firefoxBridge{firefox, chrome, edge} {
			release.Go(bridge.waitForRelease)
		}
		release.Wait()
		return true
	}
	return func() {
		stopBrowser()
		cancel()
		workers.Wait()
		<-workersDone
		tools.mu.Lock()
		done := tools.done
		tools.mu.Unlock()
		if done != nil {
			<-done
		}
	}
}

func safeDisplayName(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, v)
}

func (s *privacyTools) resetChoice() {
	if s.choiceTimer != nil {
		s.choiceTimer.Stop()
		s.choiceTimer = nil
	}
	s.fingerprint = [32]byte{}
	s.path = ""
	s.selected = nil
	s.ticket = ""
	s.deadline = time.Time{}
}

func (s *privacyTools) stateLocked() isolationReply {
	if s.selected != nil && time.Now().After(s.deadline) {
		s.resetChoice()
		s.phase = "expired"
	}
	if s.selected != nil {
		return isolationReply{s.phase, safeDisplayName(s.selected.Name()), s.ticket}
	}
	return isolationReply{Phase: s.phase, Ticket: s.runID}
}

func fingerprintOf(f *os.File) ([32]byte, error) {
	var sum [32]byte
	h := sha256.New()
	_, err := io.Copy(h, io.NewSectionReader(f, 0, maxPortableSize))
	if err == nil {
		copy(sum[:], h.Sum(nil))
	}
	return sum, err
}

func (s *privacyTools) choose(ru bool) isolationReply {
	s.mu.Lock()
	if s.done != nil || s.phase == "picking" || s.ctx.Err() != nil {
		defer s.mu.Unlock()
		return s.stateLocked()
	}
	s.resetChoice()
	s.phase = "picking"
	s.mu.Unlock()
	path, err := s.picker(ru)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = "idle"
	if err != nil {
		s.phase = "picker"
		return s.stateLocked()
	}
	if path == "" || s.ctx.Err() != nil {
		return s.stateLocked()
	}
	s.phase = "unsupported"
	f, err := portableSource(path)
	if err != nil {
		if errors.Is(err, errDownloaded) {
			s.phase = "zone"
		}
		return s.stateLocked()
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || safeDisplayName(info.Name()) != info.Name() {
		return s.stateLocked()
	}
	ticket, err := generateSecretHex(24)
	if err != nil {
		return s.stateLocked()
	}
	stamp, err := fingerprintOf(f)
	if err != nil {
		return s.stateLocked()
	}
	s.fingerprint = stamp
	s.phase, s.path, s.ticket, s.selected = "confirm", path, ticket, info
	s.deadline = time.Now().Add(2 * time.Minute)
	s.choiceTimer = time.AfterFunc(2*time.Minute, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ticket == ticket && s.phase == "confirm" {
			s.resetChoice()
			s.phase = "expired"
		}
	})
	return s.stateLocked()
}
func (s *privacyTools) action(action, ticket string) isolationReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.stateLocked()
	if action == "status" {
		return state
	}
	if action == "stop" {
		if s.done == nil || s.stop == nil || s.runID == "" || !tokenMatches(ticket, s.runID) {
			return isolationReply{Phase: "expired"}
		}
		s.phase = "stopping"
		s.stop()
		return s.stateLocked()
	}
	if s.ctx.Err() != nil || s.done != nil || s.selected == nil || s.phase != "confirm" || ticket == "" || !tokenMatches(ticket, s.ticket) {
		return isolationReply{Phase: "expired"}
	}
	if action == "discard" {
		s.resetChoice()
		s.phase = "idle"
		return s.stateLocked()
	}
	if action != "start" {
		return isolationReply{Phase: "unsupported"}
	}
	key, err := generateSecretHex(24)
	if err != nil {
		return isolationReply{Phase: "failed"}
	}
	path, info, hash := s.path, s.selected, s.fingerprint
	ctx, stop := context.WithCancel(s.ctx)
	s.stop, s.runID = stop, key
	s.resetChoice()
	s.done = make(chan struct{})
	s.phase = "starting"
	go s.run(ctx, path, info, hash)
	return s.stateLocked()
}
func (s *privacyTools) run(ctx context.Context, path string, previous os.FileInfo, expected [32]byte) {
	result := "failed"
	var p temporaryProfile
	defer func() {
		if ctx.Err() != nil {
			result = "stopped"
		}
		if p.dispose() != nil {
			result = "cleanup"
		}
		s.mu.Lock()
		s.stop()
		s.stop = nil
		s.runID = ""
		s.phase = result
		close(s.done)
		s.done = nil
		s.mu.Unlock()
	}()
	f, err := portableSource(path)
	if err != nil {
		result = "changed"
		return
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(previous, now) || now.Size() != previous.Size() || !now.ModTime().Equal(previous.ModTime()) {
		result = "changed"
		return
	}
	sum, err := fingerprintOf(f)
	if err != nil || sum != expected {
		result = "changed"
		return
	}
	if ctx.Err() != nil || p.prepare() != nil {
		return
	}
	dest, err := p.stage(f)
	if err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	code, err := containedProcess(ctx, dest, &p, func() {
		s.mu.Lock()
		if ctx.Err() == nil {
			s.phase = "running"
		}
		s.mu.Unlock()
	})
	if err == nil {
		result = "completed"
		if code != 0 {
			result = "incompatible"
		}
	}
}
func (s *privacyTools) serveIsolation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	var req struct {
		Action   string `json:"action"`
		Language string `json:"language"`
		Ticket   string `json:"ticket"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid", 400)
		return
	}
	switch req.Action {
	case "choose":
		if req.Ticket != "" || (req.Language != "ru" && req.Language != "en") {
			http.Error(w, "invalid", 400)
			return
		}
		writeJSON(w, 200, s.choose(req.Language == "ru"))
	case "start", "discard", "status", "stop":
		if req.Language != "" || ((req.Action == "status") != (req.Ticket == "")) {
			http.Error(w, "invalid", 400)
			return
		}
		writeJSON(w, 200, s.action(req.Action, req.Ticket))
	default:
		http.Error(w, "invalid", 400)
	}
}
