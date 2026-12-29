package routes

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestClockIsScopedToCurrentPath(t *testing.T) {
	for _, tc := range []struct {
		name       string
		site, a, b path
		want       int
		status     string
	}{
		{"direct", direct, direct, direct, 3, "match"},
		{"split", proxy("a"), direct, direct, 0, "different"},
		{"only-second", proxy("a"), proxy("b"), proxy("a"), 2, "match"},
		{"only-first", proxy("a"), proxy("a"), blocked, 1, "match"},
		{"blocked", blocked, direct, direct, 0, "blocked"},
		{"unknown", unknown, direct, direct, 0, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := profile{split: true, lookup: func(host, process string) path {
				if process != "firefox.exe" {
					t.Fatal("wrong process")
				}
				switch host {
				case "test.example":
					return tc.site
				case "get.geojs.io":
					return tc.a
				default:
					return tc.b
				}
			}}
			r := compare(signals{}, p, "test.example", "firefox.exe", "firefox.exe", []string{"get.geojs.io", "ipwho.is"})
			if status, mask, _ := r.ClockPlan(); mask != tc.want || status != tc.status {
				t.Fatalf("%v %v", mask, status)
			}
		})
	}
}
func TestProviderChangeDuringLookup(t *testing.T) {
	check := func(id string) Report {
		return compare(signals{}, profile{lookup: func(_, _ string) path { return proxy(id) }}, "site.example", "firefox.exe", "firefox.exe", []string{"get.geojs.io"})
	}
	first := check("private-node-1")
	if first.SamePath(check("private-node-2"), "get.geojs.io") || !first.SamePath(check("private-node-1"), "get.geojs.io") {
		t.Fatal("route continuity")
	}
	data, _ := json.Marshal(first)
	if bytes.Contains(data, []byte("private-node")) || bytes.Contains(data, []byte("site.example")) {
		t.Fatal("leaked configuration")
	}
}
