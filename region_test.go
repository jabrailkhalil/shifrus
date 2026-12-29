package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"shifrus/internal/browser"
	"shifrus/internal/geo"
)

func TestStartRequiresFreshLocation(t *testing.T) {
	previous := geo.Info{Timezone: "Europe/Berlin", Lat: 52.52, Lon: 13.405,
		HasCoordinates: true, UpdatedAt: time.Now().UTC()}
	offline := errors.New("offline")
	calls := 0
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := appState{
		browsers: []browser.Browser{{ID: "test", Path: exe}},
		fetchGeo: func(context.Context) (geo.Info, error) {
			calls++
			switch calls {
			case 1:
				return previous, nil
			case 2, 3:
				return geo.Info{}, offline
			default:
				return geo.Info{Timezone: "Asia/Tokyo", UpdatedAt: previous.UpdatedAt.Add(time.Second)}, nil
			}
		},
	}
	ctx := context.Background()
	if err := state.refreshGeo(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := state.refreshGeo(ctx, false); err != nil || calls != 1 {
		t.Fatal("focus should reuse recent data")
	}
	for i := 0; i < 2; i++ {
		if err := state.launch(ctx, "test"); !errors.Is(err, offline) {
			t.Fatalf("attempt %d: %v", i, err)
		}
		s := state.snapshot()
		if calls != i+2 || !s.GeoUnavailable || s.Geo != nil || s.LastError == "" || s.RunningBrowserID != "" ||
			s.LastGeoSuccess == nil || !s.LastGeoSuccess.Equal(previous.UpdatedAt) {
			t.Fatalf("cached location survived outage: %+v", s)
		}
	}
	if err := state.refreshGeo(ctx, true); err != nil {
		t.Fatal(err)
	}
	s := state.snapshot()
	if s.GeoUnavailable || s.Geo == nil || s.Geo.Timezone != "Asia/Tokyo" || s.Geo.HasCoordinates || s.LastError != "" {
		t.Fatalf("incorrect recovery: %+v", s)
	}
}

func TestDuplicateStartKeepsRunningSession(t *testing.T) {
	state := appState{browsers: []browser.Browser{{ID: "test"}}, runningBrowserID: "test",
		fetchGeo: func(context.Context) (geo.Info, error) { t.Fatal("duplicate launch"); return geo.Info{}, nil }}
	if err := state.launch(context.Background(), "test"); err != nil || state.snapshot().RunningBrowserID != "test" {
		t.Fatalf("duplicate Start disrupted browser: %v", err)
	}
}

func TestProviderSuccessDoesNotClearBrowserError(t *testing.T) {
	state := appState{lastError: "browser unavailable", fetchGeo: func(context.Context) (geo.Info, error) {
		return geo.Info{Timezone: "Europe/Berlin", UpdatedAt: time.Now()}, nil
	}}
	if err := state.refreshGeo(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if state.snapshot().LastError != "browser unavailable" {
		t.Fatal("unrelated error was cleared")
	}
}
