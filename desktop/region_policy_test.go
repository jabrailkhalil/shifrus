package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shifrus/internal/geo"
	"shifrus/internal/routes"
)

func TestManualZoneNeverPolls(t *testing.T) {
	a := &appState{fetchGeo: func(context.Context) (geo.Info, error) {
		t.Fatal("manual mode leaked network lookup")
		return geo.Info{}, nil
	}}
	p := regionPolicy{Zone: "Asia/Tokyo"}
	if err := a.fetchRegion(t.Context(), true, p); err != nil {
		t.Fatal(err)
	}
	a.region = p
	a.runningBrowserID = "firefox"
	a.lastGeoAttempt = time.Time{}
	if a.shouldPollGeo() {
		t.Fatal("manual session scheduled")
	}
	a.refreshActive(t.Context())
	s := a.snapshot()
	if s.Geo == nil || s.Geo.Timezone != p.Zone || s.ManualZone != p.Zone || s.Geo.HasCoordinates || s.LastGeoSuccess != nil {
		t.Fatal(s)
	}
	a.stop()
	if a.snapshot().ManualZone != "" || a.snapshot().Geo != nil {
		t.Fatal("manual state survived stop")
	}
}
func TestPolicyRejectsUnresolvedMatches(t *testing.T) {
	p := regionPolicy{Site: "test.example", Expected: "proxy"}
	for _, status := range []string{"unknown", "blocked", "split", "different", "possible"} {
		if p.warning(routes.Report{Status: status}) == "" {
			t.Fatal(status)
		}
	}
	if p.warning(routes.Report{Status: "match", Target: "direct"}) != "changed" {
		t.Fatal("silent VPN fallback")
	}
	if p.warning(routes.Report{Status: "match", Target: "proxy"}) != "" {
		t.Fatal("matching route rejected")
	}
	if (regionPolicy{}).warning(routes.Report{Status: "split"}) == "" {
		t.Fatal("no site or consent")
	}
	if (regionPolicy{ServiceOnly: true}).warning(routes.Report{Status: "split"}) != "" {
		t.Fatal("explicit service check denied")
	}
}
func TestRegionAPIInput(t *testing.T) {
	a := &appState{fetchGeo: func(context.Context) (geo.Info, error) { t.Fatal("unexpected IP check"); return geo.Info{}, nil }}
	for _, test := range []struct{ action, body string }{
		{"launch", `{"zone":"Local"}`}, {"launch", `{"zone":"UTC","serviceOnly":true}`}, {"launch", `{"zone":"Europe/Invalid"}`},
		{"preview", `{"site":"test.example","expected":"proxy","serviceOnly":true}`},
		{"preview", `{"zone":"UTC"}`}, {"preview", `{"site":"test.example"}`},
		{"routes", `{"site":"https://user:pass@site.example/path"}`}, {"routes", `{"browser":"unknown"}`},
		{"routes", `{"site":"127.0.0.1"}`}, {"routes", `{}{}`},
	} {
		w := httptest.NewRecorder()
		a.regionHandler(t.Context(), test.action)(w, httptest.NewRequest("POST", "/", strings.NewReader(test.body)))
		if w.Code != 400 {
			t.Fatalf("%v %d", test, w.Code)
		}
	}
	a.region = regionPolicy{Site: "private.example", Expected: "proxy"}
	raw, _ := json.Marshal(a.snapshot())
	if strings.Contains(string(raw), "private.example") {
		t.Fatal("target retained in state")
	}
}
func TestPreviewNeverChangesRunningProfile(t *testing.T) {
	a := &appState{runningBrowserID: "test", region: regionPolicy{Zone: "UTC"}}
	w := httptest.NewRecorder()
	a.regionHandler(t.Context(), "preview")(w, httptest.NewRequest("POST", "/", strings.NewReader("{}")))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}

func TestUniformRouteStopsWhenTunnelChanges(t *testing.T) {
	p := regionPolicy{Expected: "proxy"}
	if !p.valid("launch") || p.valid("routes") || p.warning(routes.Report{Status: "service", Target: "proxy"}) != "" {
		t.Fatal("bad global route")
	}
	for _, report := range []routes.Report{
		{Status: "service", Target: "direct"}, {Status: "service"}, {Status: "unknown"}, {Status: "split"}, {Status: "blocked"}, {Status: "possible"},
	} {
		if p.warning(report) == "" {
			t.Fatal("unexpected fallback", report)
		}
	}
}

func TestServiceLaunchRequiresUnchangedLocalReport(t *testing.T) {
	p := regionPolicy{Expected: "service"}
	if !p.valid("launch") || p.valid("preview") || p.valid("routes") ||
		(regionPolicy{Expected: "service", ServiceOnly: true}).valid("launch") ||
		(regionPolicy{Expected: "service", Site: "example.test"}).valid("launch") {
		t.Fatal("ordinary IP mode is only valid for a confirmed launch")
	}
	if p.warning(routes.Report{Status: "service"}) != "" {
		t.Fatal("ordinary network should allow explicit IP mode")
	}
	for _, report := range []routes.Report{
		{Status: "possible"}, {Status: "split"}, {Status: "blocked"},
		{Status: "service", Split: true}, {Status: "service", Target: "proxy"},
	} {
		if p.warning(report) == "" {
			t.Fatalf("route change accepted: %+v", report)
		}
	}
}
