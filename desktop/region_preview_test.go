package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
