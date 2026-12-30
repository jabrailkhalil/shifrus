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

func TestNewTargetsKeepSessionClockOnlyAcrossOutage(t *testing.T) {
	// handleEvent takes m.info when it attaches a new tab or worker.
	m := Manager{connected: true}
	m.UpdateGeo(geo.Info{
		Timezone: "Pacific/Kiritimati", Locale: "en-KI", AcceptLanguage: "en-KI,en",
		IP: "192.0.2.1", City: "example", HasCoordinates: true, Lat: 1, Lon: 2,
	})
	for i := 0; i < 2; i++ {
		m.UpdateGeo(geo.Info{})
		want := geo.Info{Timezone: "Pacific/Kiritimati", Locale: "en-KI", AcceptLanguage: "en-KI,en"}
		if m.info != want || len(locationParams(m.info)) != 0 {
			t.Fatal("unexpected session state on lookup failure", m.info)
		}
	}
	fresh := geo.Info{Timezone: "Pacific/Honolulu", Locale: "en-US"}
	m.UpdateGeo(fresh)
	if m.info != fresh {
		t.Fatal("session did not recover", m.info)
	}
	other := Manager{connected: true}
	other.UpdateGeo(geo.Info{})
	if other.info != (geo.Info{}) {
		t.Fatal("clock carried over into a new session")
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
