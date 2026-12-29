package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMacIconsStayWithOneVerifiedInstallation(t *testing.T) {
	var cache macIconCache
	root := t.TempDir()
	global := filepath.Join(root, "Applications")
	user := filepath.Join(root, "user", "Applications")
	roots := []string{global, user}
	_, one := mockMacBrowser(t, global, "Firefox", "firefox")
	meta, two := mockMacBrowser(t, user, "Firefox", "firefox")
	b := Browser{ID: "firefox", Path: one}
	read := func(string) (macInfo, error) { return macInfo{"org.mozilla.firefox", "firefox", "APPL"}, nil }
	calls := 0
	load := func(app string) []byte {
		calls++
		if filepath.Base(app) != "Firefox.app" {
			t.Fatal("expected app bundle", app)
		}
		return []byte{byte(calls)}
	}
	get := func(expect byte) {
		t.Helper()
		data := cache.get(b, roots, read, load)
		if !bytes.Equal(data, []byte{expect}) {
			t.Fatalf("expected %d, got %v", expect, data)
		}
		data[0] = 0 // A caller cannot mutate the in-memory cache.
	}
	get(1)
	get(1)
	b.Path = two
	get(2)
	if err := os.WriteFile(meta, []byte("updated application metadata"), 0600); err != nil {
		t.Fatal(err)
	}
	get(3)
	get(3)
	if err := os.Rename(two, two+".old"); err != nil {
		t.Fatal(err)
	}
	if got := cache.get(b, roots, read, load); got != nil || calls != 3 {
		t.Fatal("stale icon", calls, got)
	}
	b.ID = "fake"
	b.Path = one
	if got := cache.get(b, roots, read, load); got != nil || calls != 3 {
		t.Fatal("untrusted browser", calls, got)
	}
}

func TestMacIconChangeDuringReadIsRejected(t *testing.T) {
	var cache macIconCache
	root := t.TempDir()
	meta, path := mockMacBrowser(t, root, "Google Chrome", "Google Chrome")
	b := Browser{ID: "chrome", Path: path}
	read := func(string) (macInfo, error) { return macInfo{"com.google.Chrome", "Google Chrome", "APPL"}, nil }
	load := func(app string) []byte {
		if err := os.WriteFile(meta, []byte("different metadata"), 0600); err != nil {
			t.Fatal(err)
		}
		return []byte("unexpected")
	}
	if data := cache.get(b, []string{root}, read, load); data != nil || len(cache.entries) != 0 {
		t.Fatal("changed bundle accepted")
	}
}
