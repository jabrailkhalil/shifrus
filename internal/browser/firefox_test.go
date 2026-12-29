package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirefoxSeedsOnlyNewProfiles(t *testing.T) {
	dir := t.TempDir()
	if err := prepareFirefox(dir); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "prefs.js")
	data, err := os.ReadFile(name)
	if err != nil || !strings.Contains(string(data), "privacy.globalprivacycontrol.enabled") || !strings.Contains(string(data), "geo.provider.network.url") {
		t.Fatal(string(data), err)
	}
	if err = os.WriteFile(name, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = prepareFirefox(dir); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(name)
	if err != nil || string(data) != "existing" {
		t.Fatal("overwrote user changes")
	}
}
func TestFirefoxFamilies(t *testing.T) {
	for _, b := range []Browser{{ID: "firefox"}, {ID: "firefox-esr"}, {ID: "manual-123", Family: "firefox", Custom: true}, {ID: "manual-esr", Family: "firefox-esr", Custom: true}} {
		if !b.Firefox() {
			t.Fatal(b)
		}
	}
	if (Browser{ID: "chrome"}).Firefox() {
		t.Fatal("misidentified")
	}
}
