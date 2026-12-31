package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"shifrus/internal/geo"
	"shifrus/internal/updater"
	"testing"
	"time"
)

func TestNoIPOrCityInPanel(t *testing.T) {
	s := appState{hasGeo: true, geo: geo.Info{IP: "192.0.2.2", City: "private", Timezone: "UTC"}}
	reply := s.snapshot().Geo
	if reply.IP != "" || reply.City != "" || reply.Timezone != "UTC" || s.geo.IP == "" {
		t.Fatal("panel disclosure")
	}
}
func TestNoIdleNetworkLookups(t *testing.T) {
	a := appState{}
	if a.shouldPollGeo() {
		t.Fatal("asked before opening profile")
	}
	a.lastGeoAttempt = time.Now().Add(-time.Hour)
	if a.shouldPollGeo() {
		t.Fatal("idle requested position")
	}
	a.runningBrowserID = "firefox"
	if !a.shouldPollGeo() {
		t.Fatal("no refresh")
	}
	a.lastGeoAttempt = time.Now()
	if a.shouldPollGeo() {
		t.Fatal("refresh too soon")
	}
	a.stop()
	if a.shouldPollGeo() || a.snapshot().Geo != nil {
		t.Fatal("did not stop polling")
	}
	if u, err := updater.Default(); err != nil || updater.DefaultRepo != "jabrailkhalil/shifrus" || u != nil && (u.BaseURL != "" || len(u.PublicKey) != 32) {
		t.Fatal("updates must use the Shifrus repository and trust anchor")
	}
}
func TestSeparateBrowserManifests(t *testing.T) {
	dir := t.TempDir()
	for _, flavor := range []string{"chromium", "firefox"} {
		path, err := prepareFor(dir, flavor)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(path, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var mf struct {
			Background struct {
				Page    string
				Scripts []string
				Worker  string `json:"service_worker"`
			}
			Version string
		}
		if json.Unmarshal(b, &mf) != nil || !bundleVersion.MatchString(mf.Version) {
			t.Fatal("manifest mismatch")
		}
		if browserRelease != nil {
			if flavor == "firefox" && mf.Background.Page != "background.html" || flavor == "chromium" && mf.Background.Worker != "combined.js" {
				t.Fatal(mf)
			}
		} else if (flavor == "firefox") != (len(mf.Background.Scripts) == 1) || (flavor == "chromium") != (mf.Background.Worker == "worker.js") {
			t.Fatal(mf)
		}
	}
	if _, err := prepareFor(dir, "../firefox"); err == nil {
		t.Fatal("accepted non-browser format")
	}
}
