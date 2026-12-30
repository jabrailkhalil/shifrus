package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"shifrus/internal/geo"
)

var allowedTargetTypes = map[string]bool{
	"page":           true,
	"iframe":         true,
	"worker":         true,
	"service_worker": true,
	"shared_worker":  true,
}

var nestedAutoAttachTypes = map[string]bool{
	"page":   true,
	"iframe": true,
}

type session struct {
	targetID string
	frame    bool
}

type Manager struct {
	ws        *WSConn
	userAgent string
	nextID    atomic.Int64

	applyMu   sync.Mutex // keep attach and refresh batches in order
	mu        sync.RWMutex
	connected bool
	closed    bool
	info      geo.Info
	revision  uint64
	errors    map[setting]string
	sessions  map[string]session
	targets   map[string]string // targetID -> sessionID
	pending   map[int64]pendingRequest
	done      chan struct{}
}

type pendingKind int

type setting struct {
	session string
	kind    pendingKind
}

type pendingRequest struct {
	setting
	revision uint64
}

const (
	pendingGetTargets pendingKind = iota + 1
	pendingSetTimezone
	pendingSetLocation
)

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
}

type versionResponse struct {
	UserAgent            string `json:"User-Agent"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func isLoopbackWSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "ws" {
		return false
	}
	host := u.Hostname()
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func Connect(ctx context.Context, port int, origin string, initial geo.Info) (*Manager, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/version", port)
	client := &http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
	}

	deadline := time.Now().Add(15 * time.Second)
	var ver versionResponse
	var lastErr error

	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err == nil {
			ver = versionResponse{}
			decErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&ver)
			resp.Body.Close()
			if decErr == nil && ver.WebSocketDebuggerURL != "" {
				lastErr = nil
				break
			}
			lastErr = decErr
		} else {
			lastErr = err
		}

		timer := time.NewTimer(150 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	if ver.WebSocketDebuggerURL == "" {
		if lastErr != nil {
			return nil, fmt.Errorf("cdp endpoint unavailable: %w", lastErr)
		}
		return nil, fmt.Errorf("cdp endpoint on port %d did not respond in time", port)
	}
	if !isLoopbackWSURL(ver.WebSocketDebuggerURL) {
		return nil, fmt.Errorf("refusing non-loopback cdp websocket url")
	}

	ws, err := DialWS(ver.WebSocketDebuggerURL, origin)
	if err != nil {
		return nil, fmt.Errorf("connect cdp ws: %w", err)
	}

	m := &Manager{
		ws:        ws,
		userAgent: ver.UserAgent,
		connected: true,
		info:      initial,
		sessions:  make(map[string]session),
		targets:   make(map[string]string),
		pending:   make(map[int64]pendingRequest),
		errors:    make(map[setting]string),
		done:      make(chan struct{}),
	}

	go m.readLoop()

	m.send("", "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": true,
		"flatten":                true,
	}, 0)
	m.send("", "Target.getTargets", map[string]any{}, pendingGetTargets)

	return m, nil
}

func (m *Manager) Connected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.connected && !m.closed
}

func (m *Manager) ActiveSessions() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

func (m *Manager) LastError() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.connected && !m.closed {
		return "Browser disconnected. Stop and start the session again."
	}
	for _, message := range m.errors {
		return message
	}
	return ""
}

func (m *Manager) UpdateGeo(info geo.Info) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.Lock()
	m.revision++
	// A temporary lookup failure must not make new tabs fall back to
	// the device clock while open tabs still use the previous zone.
	// Only retain clock and language settings inside this browser session.
	if info.Timezone == "" {
		info = geo.Info{
			Timezone:       m.info.Timezone,
			Locale:         m.info.Locale,
			AcceptLanguage: m.info.AcceptLanguage,
		}
	}
	m.info = info
	if m.closed || !m.connected {
		m.mu.Unlock()
		return
	}
	frames := make(map[string]bool, len(m.sessions))
	for sid, target := range m.sessions {
		frames[sid] = target.frame
	}
	m.mu.Unlock()

	for sid, frame := range frames {
		m.applyToSession(sid, frame, info)
	}
}

func (m *Manager) CloseBrowser() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	connected := m.connected
	m.mu.Unlock()

	if connected {
		m.send("", "Browser.close", nil, 0)
		select {
		case <-m.done:
		case <-time.After(500 * time.Millisecond):
		}
	}
	m.Close()
}

func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.connected = false
	m.mu.Unlock()
	_ = m.ws.Close()
}

func (m *Manager) send(sessionID, method string, params any, kind pendingKind) int64 {
	id := m.nextID.Add(1)
	if kind != 0 {
		m.mu.Lock()
		m.pending[id] = pendingRequest{setting{sessionID, kind}, m.revision}
		m.mu.Unlock()
	}

	msg := map[string]any{
		"id":     id,
		"method": method,
	}
	if params != nil {
		msg["params"] = params
	}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}

	data, err := json.Marshal(msg)
	if err != nil {
		if kind != 0 {
			m.mu.Lock()
			delete(m.pending, id)
			m.mu.Unlock()
		}
		return id
	}
	if err := m.ws.WriteText(data); err != nil {
		m.mu.Lock()
		m.connected = false
		if kind != 0 {
			delete(m.pending, id)
		}
		m.mu.Unlock()
	}
	return id
}

func locationParams(info geo.Info) map[string]any {
	if !info.HasCoordinates {
		// In CDP an empty override means POSITION_UNAVAILABLE. Clearing the
		// override entirely would allow the device's real location through.
		return map[string]any{}
	}
	return map[string]any{
		"latitude":  info.Lat,
		"longitude": info.Lon,
		"accuracy":  100,
	}
}

func (m *Manager) applyToSession(sessionID string, frame bool, info geo.Info) {
	if sessionID == "" {
		return
	}
	if info.Timezone != "" {
		m.send(sessionID, "Emulation.setTimezoneOverride", map[string]any{
			"timezoneId": info.Timezone,
		}, pendingSetTimezone)
	}
	if info.Locale != "" {
		m.send(sessionID, "Emulation.setLocaleOverride", map[string]any{
			"locale": info.Locale,
		}, 0)
	}
	// Worker targets do not expose the Geolocation API.
	if frame {
		m.send(sessionID, "Emulation.setGeolocationOverride", locationParams(info), pendingSetLocation)
	}
	if m.userAgent != "" && info.AcceptLanguage != "" {
		m.send(sessionID, "Emulation.setUserAgentOverride", map[string]any{
			"userAgent":      m.userAgent,
			"acceptLanguage": info.AcceptLanguage,
		}, 0)
	}
}

func (m *Manager) readLoop() {
	defer func() {
		m.mu.Lock()
		m.connected = false
		clear(m.pending)
		m.mu.Unlock()
		close(m.done)
	}()

	for {
		data, err := m.ws.ReadText()
		if err != nil {
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		if msg.ID > 0 {
			m.handleResponse(msg)
			continue
		}
		if msg.Method != "" {
			m.handleEvent(msg)
		}
	}
}

func (m *Manager) handleResponse(msg cdpMessage) {
	m.mu.Lock()
	req, ok := m.pending[msg.ID]
	delete(m.pending, msg.ID)
	if ok && req.kind != pendingGetTargets && req.revision == m.revision {
		if _, active := m.sessions[req.session]; active {
			if msg.Error == nil {
				delete(m.errors, req.setting)
			} else {
				name := "time zone"
				if req.kind == pendingSetLocation {
					name = "location"
				}
				m.errors[req.setting] = fmt.Sprintf("Browser %s: %s", name, msg.Error.Message)
			}
		}
	}
	m.mu.Unlock()

	if !ok || msg.Error != nil || req.kind != pendingGetTargets || len(msg.Result) == 0 {
		return
	}

	var res struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
		} `json:"targetInfos"`
	}
	if err := json.Unmarshal(msg.Result, &res); err != nil {
		return
	}
	for _, t := range res.TargetInfos {
		if !allowedTargetTypes[t.Type] || t.TargetID == "" {
			continue
		}
		m.mu.RLock()
		_, alreadyAttached := m.targets[t.TargetID]
		m.mu.RUnlock()
		if alreadyAttached {
			continue
		}
		m.send("", "Target.attachToTarget", map[string]any{
			"targetId": t.TargetID,
			"flatten":  true,
		}, 0)
	}
}

func (m *Manager) handleEvent(msg cdpMessage) {
	switch msg.Method {
	case "Target.attachedToTarget":
		var p struct {
			SessionID          string `json:"sessionId"`
			WaitingForDebugger bool   `json:"waitingForDebugger"`
			TargetInfo         struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
			} `json:"targetInfo"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil || p.SessionID == "" {
			return
		}

		if allowedTargetTypes[p.TargetInfo.Type] {
			m.applyMu.Lock()
			defer m.applyMu.Unlock()
			m.mu.Lock()
			frame := nestedAutoAttachTypes[p.TargetInfo.Type]
			m.sessions[p.SessionID] = session{p.TargetInfo.TargetID, frame}
			if p.TargetInfo.TargetID != "" {
				m.targets[p.TargetInfo.TargetID] = p.SessionID
			}
			info := m.info
			m.mu.Unlock()

			if frame {
				m.send(p.SessionID, "Target.setAutoAttach", map[string]any{
					"autoAttach":             true,
					"waitForDebuggerOnStart": true,
					"flatten":                true,
				}, 0)
			}
			m.applyToSession(p.SessionID, frame, info)
		}

		if p.WaitingForDebugger {
			m.send(p.SessionID, "Runtime.runIfWaitingForDebugger", nil, 0)
		}

	case "Target.detachedFromTarget":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil || p.SessionID == "" {
			return
		}
		m.mu.Lock()
		if target, ok := m.sessions[p.SessionID]; ok {
			tid := target.targetID
			delete(m.sessions, p.SessionID)
			delete(m.errors, setting{p.SessionID, pendingSetTimezone})
			delete(m.errors, setting{p.SessionID, pendingSetLocation})
			if tid != "" && m.targets[tid] == p.SessionID {
				delete(m.targets, tid)
			}
		}
		m.mu.Unlock()
	}
}
