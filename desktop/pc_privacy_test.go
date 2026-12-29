package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"shifrus/internal/geo"
)

func TestConnectionsAreAggregatedAndPrivate(t *testing.T) {
	counts := map[uint32]int{}
	put := binary.LittleEndian.PutUint32
	for _, tc := range []struct {
		is6                        bool
		stride, remote, state, pid int
		rows                       []string
	}{
		{false, 24, 12, 0, 20, []string{"192.0.2.1", "127.0.0.1", "10.0.0.1", "192.168.0.1", "172.16.0.1", "169.254.1.1", "100.65.0.5", "224.1.1.1", "0.0.0.0", "192.0.2.1"}},
		{true, 56, 24, 48, 52, []string{"2001:db8::1", "::1", "::", "fc00::1", "fe80::a", "::ffff:10.1.2.3", "2001:db8::2"}},
	} {
		table := make([]byte, 4+tc.stride*len(tc.rows))
		put(table, uint32(len(tc.rows)))
		for i, s := range tc.rows {
			row := table[4+i*tc.stride:]
			copy(row[tc.remote:], netip.MustParseAddr(s).AsSlice())
			put(row[tc.state:], 5)
			if i == len(tc.rows)-1 {
				put(row[tc.state:], 2)
			}
			put(row[tc.pid:], uint32(tc.stride))
		}
		if countTable(table, tc.is6, counts) != nil {
			t.Fatal("valid table")
		}
		if countTable(table[:len(table)-1], tc.is6, counts) == nil {
			t.Fatal("truncation")
		}
	}
	if !reflect.DeepEqual(counts, map[uint32]int{24: 1, 56: 1}) {
		t.Fatal(counts)
	}
	counts[42] = 1
	entries := groupConnections(counts, func(pid uint32) string {
		if pid == 42 {
			return ""
		}
		return "C:\\profile\\someone\\Example\u202e.exe"
	})
	if !reflect.DeepEqual(entries, []appConnections{{"Example.exe", 2}, {"", 1}}) {
		t.Fatal(entries)
	}
}

func TestPCPrivacyHasNoArbitraryTargets(t *testing.T) {
	for _, path := range []string{"foo", "camera/path", "file:///local", "https://invalid", ""} {
		w := httptest.NewRecorder()
		servePCPrivacy(w, httptest.NewRequest(http.MethodPost, "/api/privacy/"+path, nil))
		if w.Code != 404 {
			t.Fatal(path)
		}
	}
	w := httptest.NewRecorder()
	servePCPrivacy(w, httptest.NewRequest(http.MethodGet, "/api/privacy/connections", nil))
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
	for _, uri := range privacySettings {
		if !strings.HasPrefix(uri, "ms-settings:") {
			t.Fatal(uri)
		}
	}
}

func TestStoppedProfileDoesNotFetchOrKeepRegion(t *testing.T) {
	calls := 0
	a := appState{fetchGeo: func(context.Context) (geo.Info, error) {
		calls++
		return geo.Info{IP: "192.0.2.10", City: "private", Timezone: "UTC", Lat: 51, Lon: 2, HasCoordinates: true, UpdatedAt: time.Now()}, nil
	}}
	a.refreshActive(context.Background())
	if calls != 0 {
		t.Fatal("looked up IP before launch")
	}
	a.runningBrowserID = "firefox"
	a.refreshActive(context.Background())
	if calls != 1 || a.geo.IP != "" || a.geo.City != "" || a.geo.Lat != 51 {
		t.Fatal("session minimisation")
	}
	reply := a.snapshot()
	if reply.Geo == nil || reply.Geo.Lat != 0 || reply.Geo.Lon != 0 {
		t.Fatal("panel reads coordinates")
	}
	a.stop()
	a.refreshActive(context.Background())
	if calls != 1 || a.snapshot().Geo != nil {
		t.Fatal("post-stop read")
	}
}

func TestLateResponseDiscardedOnExit(t *testing.T) {
	waiting, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	a := appState{runningBrowserID: "chrome", browserDone: make(chan struct{}), fetchGeo: func(context.Context) (geo.Info, error) {
		close(waiting)
		<-release
		return geo.Info{Timezone: "UTC", Lat: 51, Lon: 2, HasCoordinates: true}, nil
	}}
	go func() { defer close(done); a.refreshActive(context.Background()) }()
	<-waiting
	close(a.browserDone)
	a.stop()
	close(release)
	<-done
	if a.snapshot().Geo != nil {
		t.Fatal("restored a stopped profile")
	}
}

func TestNoSensitiveStateInConnectionSummary(t *testing.T) {
	data, err := json.Marshal(connectionSummary{Apps: groupConnections(map[uint32]int{4747: 2}, func(uint32) string { return "X:/Home/person/Test.exe" })})
	if err != nil || string(data) != "{\"apps\":[{\"name\":\"Test.exe\",\"count\":2}],\"partial\":false}" {
		t.Fatalf("%s %v", data, err)
	}
}
