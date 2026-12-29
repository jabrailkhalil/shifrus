package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestExtensionExport(t *testing.T) {
	root := t.TempDir()
	path, err := prepareExtension(root)
	if err != nil {
		t.Fatal(err)
	}
	if again, e := prepareExtension(root); e != nil || again != path {
		t.Fatalf("repeat %v", e)
	}
	for _, name := range []string{"worker.js", "firefox-bridge.js", "claude-filter.js", "clock.js", "region.js", "privacy.js", "domains.js", "clean-link.js", "link-rules.js", "site-index.js", "aliases.dat", "LICENSE-AdGuard.txt", "LICENSE-Link-Wash.txt", "LICENSE-Time-Travel.txt", "NOTICE-AdAway.txt", "popup.html", "popup.css", "popup.js", "icon.png"} {
		if info, e := os.Stat(filepath.Join(path, name)); e != nil || info.Size() < 24 {
			t.Fatalf("missing %s", name)
		}
	}
	extra := filepath.Join(path, "unexpected.js")
	if err := os.WriteFile(extra, []byte("unexpected"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareExtension(root); err == nil {
		t.Fatal("unreviewed extra file accepted")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "manifest.json")
	data, e := os.ReadFile(file)
	if e != nil || !json.Valid(data) {
		t.Fatal("missing manifest")
	}
	if err := os.WriteFile(file, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e := prepareExtension(root); e == nil {
		t.Fatal("accepted changed folder")
	}
	data, _ = os.ReadFile(file)
	if string(data) != "edited" {
		t.Fatal("overwritten user's changes")
	}
}

func TestExtensionExportRequiresTokenAndPost(t *testing.T) {
	h := withSecurityMiddleware(http.HandlerFunc(exportExtension), "127.0.0.1", "http://127.0.0.1", "test")
	for _, test := range []struct {
		method, token string
		status        int
	}{{"POST", "invalid", http.StatusUnauthorized}, {"GET", "test", http.StatusMethodNotAllowed}} {
		r := httptest.NewRequest(test.method, "http://127.0.0.1/api/extension", nil)
		r.Header.Set("X-App-Token", test.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("%s got %d", test.method, w.Code)
		}
	}
}
