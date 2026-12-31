package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestExtensionBundledIdentity(t *testing.T) {
	raw, err := tabExtension.ReadFile("firefox/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	version, e := checkBundledManifest(raw, true)
	if e != nil {
		t.Fatal(e)
	}
	js, err := tabExtension.ReadFile("src/firefox-bridge.js")
	if err != nil || !bytes.Contains(js, []byte(firefoxHostName)) {
		t.Fatal("host name mismatch")
	}
	chromium, err := tabExtension.ReadFile("src/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if v, e := checkBundledManifest(chromium, false); e != nil || v != version {
		t.Fatal("mismatched exports", e)
	}
	for _, key := range []string{firefoxExtension, "nativeMessaging", "privacy", version} {
		altered := bytes.Replace(raw, []byte(key), []byte("invalid"), 1)
		if _, e := checkBundledManifest(altered, true); e == nil {
			t.Fatal("invalid Firefox manifest", key)
		}
	}
	if _, e := checkBundledManifest(chromium, true); e == nil {
		t.Fatal("wrong manifest for Firefox")
	}
	if _, e := checkBundledManifest(raw, false); e == nil {
		t.Fatal("native host in Chromium payload")
	}
}

func TestExtensionRejectSymlinkAndRelativeRoot(t *testing.T) {
	if _, e := prepareFor("relative", "firefox-zip"); e == nil {
		t.Fatal("relative export")
	}
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	if _, e := prepareFor(link, "firefox-zip"); e == nil {
		t.Fatal("linked export")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestFirefoxFolderHasOneReadyToLoadZip(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Тест профиля")
	folder, err := prepareFor(root, "firefox-zip")
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadDir(folder)
	if err != nil || len(list) != 1 || list[0].Name() != "Shifrus.zip" {
		t.Fatalf("picker contents %v %v", list, err)
	}
	filename := filepath.Join(folder, "Shifrus.zip")
	r, err := zip.OpenReader(filename)
	if err != nil {
		t.Fatal(err)
	}
	if browserRelease != nil {
		want, err := fs.ReadFile(browserRelease, "bundles/Firefox.zip")
		got, e := os.ReadFile(filename)
		if err != nil || e != nil || !bytes.Equal(want, got) {
			t.Fatal("Firefox release archive changed during export")
		}
	} else {
		entries, _ := tabExtension.ReadDir("src")
		if len(entries) != len(r.File) {
			t.Fatal("missing ZIP members")
		}
		for i, part := range r.File {
			if part.Name != entries[i].Name() {
				t.Fatal("unexpected file or subdirectory", part.Name)
			}
			data, err := fs.ReadFile(r, part.Name)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := tabExtension.ReadFile(bundlePath(part.Name, "firefox"))
			if err != nil || !bytes.Equal(expected, data) {
				t.Fatal("wrong Firefox payload", part.Name)
			}
		}
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if again, e := prepareFor(root, "firefox-zip"); e != nil || again != folder {
		t.Fatalf("repeat %v", e)
	}
	for _, name := range []string{"another.zip", "Shifrus.zip"} {
		item := filepath.Join(folder, name)
		if err = os.WriteFile(item, []byte("edited"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, e := prepareFor(root, "firefox-zip"); e == nil {
			t.Fatal("unexpected picker contents accepted")
		}
		if data, err := os.ReadFile(item); err != nil || string(data) != "edited" {
			t.Fatal("overwritten file", name)
		}
		if name == "another.zip" {
			if err = os.Remove(item); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestExtensionExport(t *testing.T) {
	root := t.TempDir()
	path, err := prepareExtension(root)
	if err != nil {
		t.Fatal(err)
	}
	if again, e := prepareExtension(root); e != nil || again != path {
		t.Fatalf("repeat %v", e)
	}
	required := []string{"adblock.js", "ad-counts.js", "site-scope.js", "ads-easy.json", "ads-ru.json", "ads-privacy.json", "ads-away.json", "NOTICE-Ads.txt", "worker.js", "firefox-bridge.js", "claude-filter.js", "clock.js", "region.js", "privacy.js", "domains.js", "clean-link.js", "link-rules.js", "site-index.js", "aliases.dat", "LICENSE-AdGuard.txt", "LICENSE-Link-Wash.txt", "LICENSE-Time-Travel.txt", "NOTICE-AdAway.txt", "popup.html", "popup.css", "popup.js", "icon.png"}
	if browserRelease != nil {
		required = []string{"combined.js", "js/background.js", "firefox-bridge.js", "worker.js", "dashboard.html", "blocker.html", "manifest.json", "SHIFRUS-NOTICE.txt"}
	}
	for _, name := range required {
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

func TestExtensionRejectsUnexpectedExportRequests(t *testing.T) {
	const origin = "http://127.0.0.1:49189"
	for _, tc := range []struct {
		origin string
		query  string
		size   int64
	}{
		{"", "format=chromium", 0},
		{"https://example.test", "format=firefox", 0},
		{origin, "format=firefox-zip", 7},
		{origin, "format=foo", 0},
		{origin, "format=chromium&format=firefox", 0},
		{origin, "format=firefox&path=other", 0},
	} {
		r := httptest.NewRequest(http.MethodPost, origin+"/api/extension?"+tc.query, nil)
		r.Header.Set("Origin", tc.origin)
		r.ContentLength = tc.size
		w := httptest.NewRecorder()
		exportExtension(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("unexpected status for %+v: %d", tc, w.Code)
		}
	}
}

func TestFirefoxRevealAllowsFinderMetadataOnlyForZip(t *testing.T) {
	dir := t.TempDir()
	for _, format := range []string{"firefox-zip", "firefox"} {
		folder, err := prepareFor(dir, format)
		if err != nil {
			t.Fatal(err)
		}
		metadata := filepath.Join(folder, ".DS_Store")
		if err := os.WriteFile(metadata, []byte("metadata"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err = prepareFor(dir, format)
		if (err == nil) != (format == "firefox-zip") {
			t.Fatal(format, err)
		}
		if content, e := os.ReadFile(metadata); e != nil || string(content) != "metadata" {
			t.Fatal(e)
		}
	}
}
