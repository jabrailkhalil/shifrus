package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"shifrus/internal/geo"
)

// Firefox exposes WebDriver BiDi instead of Chromium's DevTools protocol.
// Only the new, loopback-only process created by LaunchVPN is targeted.
// Default user context settings cover existing and future ordinary tabs.
// Do not subscribe to browsing events or read page contents.
type Firefox struct {
	ws        *WSConn
	exchange  sync.Mutex
	seq       uint64
	mu        sync.RWMutex
	connected bool
	warning   string
}

func ConnectFirefox(ctx context.Context, port int, initial geo.Info) (*Firefox, error) {
	endpoint := fmt.Sprintf("ws://127.0.0.1:%d/session", port)
	deadline := time.Now().Add(18 * time.Second)
	var ws *WSConn
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var err error
		ws, err = DialWS(endpoint, "")
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	if ws == nil {
		return nil, fmt.Errorf("Firefox did not open a local session")
	}
	f := &Firefox{ws: ws, connected: true}
	cancelHandshake := context.AfterFunc(ctx, f.Close)
	defer cancelHandshake()
	if err := f.call("session.new", map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{}}}); err != nil {
		f.Close()
		return nil, err
	}
	if ctx.Err() != nil {
		f.Close()
		return nil, ctx.Err()
	}
	f.UpdateGeo(initial)
	return f, nil
}

func (f *Firefox) call(method string, params map[string]any) error {
	f.exchange.Lock()
	defer f.exchange.Unlock()
	if !f.Connected() {
		return fmt.Errorf("session closed")
	}
	f.seq++
	body, err := json.Marshal(map[string]any{"id": f.seq, "method": method, "params": params})
	if err != nil {
		return err
	}
	timeout := 4 * time.Second
	if method == "session.new" {
		// A cold profile can accept the socket before its first window is ready.
		timeout = 16 * time.Second
	}
	if err = f.ws.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if err = f.ws.WriteText(body); err != nil {
		f.Close()
		return err
	}
	for {
		raw, err := f.ws.ReadText()
		if err != nil {
			f.Close()
			return err
		}
		var reply struct {
			ID    uint64
			Type  string
			Error string
		}
		if err = json.Unmarshal(raw, &reply); err != nil {
			return err
		}
		if reply.ID != f.seq {
			continue
		}
		if reply.Type != "success" {
			return fmt.Errorf("%s: %s", method, reply.Error)
		}
		return nil
	}
}

type override struct {
	name     string
	property string
	value    any
}

func firefoxOverrides(info geo.Info) []override {
	// A null timezone in BiDi restores the device clock. During a temporary
	// failure clear the old position, leaving the session clock in place.
	// The separate profile disables OS and network location providers.
	position := override{"Geolocation", "coordinates", nil}
	if info.Timezone == "" {
		return []override{position}
	}
	var locale any
	if info.Locale != "" {
		locale = info.Locale
	}
	if info.HasCoordinates {
		position = override{"Geolocation", "coordinates", map[string]any{"latitude": info.Lat, "longitude": info.Lon, "accuracy": 5000}}
	}
	return []override{position, {"Timezone", "timezone", info.Timezone}, {"Locale", "locale", locale}}
}

func (f *Firefox) UpdateGeo(info geo.Info) {
	var warning string
	for _, op := range firefoxOverrides(info) {
		if err := f.call("emulation.set"+op.name+"Override", map[string]any{
			"userContexts": []string{"default"}, op.property: op.value,
		}); err != nil && warning == "" {
			warning = "Firefox: " + err.Error()
		}
	}
	f.mu.Lock()
	f.warning = warning
	f.mu.Unlock()
}
func (f *Firefox) Connected() bool { f.mu.RLock(); defer f.mu.RUnlock(); return f.connected }
func (f *Firefox) ActiveSessions() int {
	if f.Connected() {
		return 1
	}
	return 0
}
func (f *Firefox) LastError() string { f.mu.RLock(); defer f.mu.RUnlock(); return f.warning }
func (f *Firefox) CloseBrowser() {
	_ = f.call("browser.close", map[string]any{})
	f.Close()
}
func (f *Firefox) Close() {
	f.mu.Lock()
	f.connected = false
	f.mu.Unlock()
	_ = f.ws.Close()
}
