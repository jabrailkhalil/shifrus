package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"shifrus/internal/browser"
	"shifrus/internal/geo"
)

func TestRegionPreviewRequiresExplicitChoice(t *testing.T) {
	const origin = "http://127.0.0.1:8137"
	const service = `{"serviceOnly":true}`
	for _, tc := range []struct {
		name, body, origin, contentType, query string
		want                                   int
	}{
		{"empty", "", origin, "application/json", "", 400},
		{"null", "null", origin, "application/json", "", 400},
		{"no policy", "{}", origin, "application/json", "", 400},
		{"route alone", `{"expected":"direct"}`, origin, "application/json", "", 400},
		{"service disabled", `{"serviceOnly":false}`, origin, "application/json", "", 400},
		{"no origin", service, "", "application/json", "", 400},
		{"other origin", service, "https://example.invalid", "application/json", "", 400},
		{"wrong type", service, origin, "text/plain", "", 400},
		{"query", service, origin, "application/json", "?site=private.example", 400},
		{"service chosen", service, origin, "application/json", "", 200},
		{"site and route", `{"site":"private.example","expected":"proxy"}`, origin, "application/json", "", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			a := &appState{fetchGeo: func(context.Context) (geo.Info, error) {
				calls++
				return geo.Info{Timezone: "UTC", UpdatedAt: time.Now()}, nil
			}}
			r := httptest.NewRequest("POST", origin+"/api/preview"+tc.query, strings.NewReader(tc.body))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			a.regionHandler(t.Context(), "preview")(w, r)
			wantCalls := 0
			if tc.want == 200 {
				wantCalls = 1
			}
			if w.Code != tc.want || calls != wantCalls || strings.Contains(w.Body.String(), "private.example") {
				t.Fatalf("status %d, requests %d", w.Code, calls)
			}
		})
	}
}

func TestRegionPreviewCancelledBeforeLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := httptest.NewRequestWithContext(ctx, "POST", "http://127.0.0.1/api/preview", strings.NewReader(`{"serviceOnly":true}`))
	r.Header.Set("Origin", "http://127.0.0.1")
	r.Header.Set("Content-Type", "application/json")
	a := &appState{fetchGeo: func(context.Context) (geo.Info, error) {
		t.Fatal("canceled preview made a location request")
		return geo.Info{}, nil
	}}
	a.regionHandler(t.Context(), "preview")(httptest.NewRecorder(), r)
}

func TestRegionLaunchRequiresMode(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, payload string
		cancel        bool
		calls         int
	}{
		{"browser only", `{"browserId":"test"}`, false, 0},
		{"disabled", `{"browserId":"test","serviceOnly":false}`, false, 0},
		{"cancelled", `{"browserId":"test","serviceOnly":true}`, true, 0},
		{"service", `{"browserId":"test","serviceOnly":true}`, false, 1},
		{"checked route", `{"browserId":"test","expected":"direct"}`, false, 1},
		{"checked site", `{"browserId":"test","site":"test.example","expected":"proxy"}`, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			a := &appState{browsers: []browser.Browser{{ID: "test", Path: exe}},
				fetchGeo: func(context.Context) (geo.Info, error) {
					calls++
					// Stop before any real browser launch.
					return geo.Info{}, errors.New("test provider offline")
				}}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			req := httptest.NewRequestWithContext(ctx, "POST", "http://127.0.0.1/api/launch", strings.NewReader(tc.payload))
			w := httptest.NewRecorder()
			a.regionHandler(t.Context(), "launch")(w, req)
			if w.Code != 400 || calls != tc.calls || a.runningBrowserID != "" {
				t.Fatalf("status %d, provider calls %d", w.Code, calls)
			}
		})
	}
	for _, p := range []regionPolicy{{Zone: "UTC"}, {Zone: "Europe/Paris"}, {Expected: "proxy"}, {ServiceOnly: true}} {
		if !p.valid("launch") {
			t.Fatalf("valid mode rejected: %+v", p)
		}
	}
}

func TestRegionLaunchDiscardsCancelledResult(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls int
	a := &appState{browsers: []browser.Browser{{ID: "test", Path: exe}},
		fetchGeo: func(lookup context.Context) (geo.Info, error) {
			calls++
			cancel()
			if !errors.Is(lookup.Err(), context.Canceled) {
				t.Fatal("request cancellation did not reach provider")
			}
			// A late response must never populate the panel or start a profile.
			return geo.Info{Lat: 12, Lon: 34, HasCoordinates: true}, nil
		}}
	req := httptest.NewRequestWithContext(ctx, "POST", "http://127.0.0.1/api/launch", strings.NewReader(`{"browserId":"test","serviceOnly":true}`))
	w := httptest.NewRecorder()
	a.regionHandler(t.Context(), "launch")(w, req)
	if w.Code != 400 || calls != 1 || a.hasGeo || a.geo != (geo.Info{}) || a.runningBrowserID != "" || a.shouldPollGeo() {
		t.Fatal("late result survived cancellation")
	}
}
