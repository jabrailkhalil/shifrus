package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebProfileUsesNoRemoteControl(t *testing.T) {
	for _, id := range []string{"firefox", "chrome", "edge", "brave", "vivaldi", "chromium"} {
		t.Run(id, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "web-profiles", "claude", id)
			start := func(b Browser, args []string, tz string) (*Process, error) {
				if tz != "" || args[len(args)-1] != "https://claude.ai/" {
					t.Fatal(args)
				}
				all := strings.Join(args, " ")
				if !strings.Contains(all, dir) || strings.Contains(all, "remote-debugging") || strings.Contains(all, "--lang") || strings.Contains(all, "--proxy") || strings.Contains(all, "--load-extension") {
					t.Fatal(all)
				}
				return nil, nil
			}
			b := Browser{ID: id}
			if _, err := launchWebIn(b, base, start); err != nil {
				t.Fatal(err)
			}
			prefs := filepath.Join(dir, "Default", "Preferences")
			marker := `"geolocation":2`
			if b.Firefox() {
				prefs = filepath.Join(dir, "prefs.js")
				marker = `"permissions.default.geo", 2`
			}
			data, err := os.ReadFile(prefs)
			if err != nil || !strings.Contains(string(data), marker) {
				t.Fatal("missing location default", err)
			}
			if err := os.WriteFile(prefs, []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := launchWebIn(b, base, start); err != nil {
				t.Fatal(err)
			}
			v, err := os.ReadFile(prefs)
			if err != nil || string(v) != "existing" {
				t.Fatal("overwrote profile")
			}
		})
	}
	for _, b := range []Browser{{ID: "../chrome", Family: "chrome"}, {ID: "bad:name", Family: "chrome"}, {ID: "chrome.", Family: "edge"}, {ID: `other\child`, Family: "chrome"}, {ID: "unknown"}, {ID: "..", Family: "firefox"}} {
		if WebSupported(b) {
			t.Fatal("unsupported profile", b.ID)
		}
	}
}
