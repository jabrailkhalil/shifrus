package cdp

import (
	"testing"

	"shifrus/internal/geo"
)

func TestUnavailableIsDifferentFromZero(t *testing.T) {
	if p := locationParams(geo.Info{Lat: 52, Lon: 13}); p == nil || len(p) != 0 {
		t.Fatalf("expected explicit empty override, got %#v", p)
	}
	params := locationParams(geo.Info{HasCoordinates: true})
	if params["latitude"] != float64(0) || params["longitude"] != float64(0) {
		t.Fatalf("zero point lost: %#v", params)
	}
}

func TestLocationErrorScopedToSessionAndRevision(t *testing.T) {
	location := setting{"tab", pendingSetLocation}
	zone := setting{"tab", pendingSetTimezone}
	m := Manager{connected: true, revision: 2,
		sessions: map[string]session{"tab": {targetID: "active", frame: true}},
		pending: map[int64]pendingRequest{
			1: {location, 2}, 2: {zone, 2}, 3: {location, 1}, 4: {location, 2}, 5: {setting{"closed", pendingSetLocation}, 2},
		}, errors: make(map[setting]string)}
	m.handleResponse(cdpMessage{ID: 1, Error: &cdpError{Message: "unavailable"}})
	m.handleResponse(cdpMessage{ID: 2})
	m.handleResponse(cdpMessage{ID: 3})
	if m.LastError() == "" {
		t.Fatal("unrelated response hid the location error")
	}
	m.handleResponse(cdpMessage{ID: 4})
	m.handleResponse(cdpMessage{ID: 5, Error: &cdpError{Message: "closed tab"}})
	if m.LastError() != "" || len(m.pending) != 0 {
		t.Fatal("stale error or pending request")
	}
}
