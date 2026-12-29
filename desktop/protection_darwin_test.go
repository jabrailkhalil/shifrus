//go:build darwin && cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Use the real CFPreferences daemon and the real file writer. Only a fresh
// private test domain and a temporary copy of a hosts file may be modified.
func TestDarwinApplyAndRestore(t *testing.T) {
	previous := preferences
	defer func() { preferences = previous }()
	token, err := generateSecretHex(12)
	if err != nil {
		t.Fatal(err)
	}
	preferences = append([]settingSpec{}, macPreferences...)
	for i := range preferences {
		preferences[i].path = "dev.clickn.shifrus.tests." + token
	}
	store := macStore{}
	for _, s := range preferences {
		v, err := store.read(s)
		if err != nil || v != absentValue {
			t.Fatal("not a fresh domain", s.id, v, err)
		}
		defer preferenceValue(s, -1)
	}
	if err := store.replace(preferences[0], absentValue, 1); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	custom := []byte("# Private entries\n127.0.0.1 localhost\n::1 localhost\n")
	if err := os.WriteFile(path, custom, 0644); err != nil {
		t.Fatal(err)
	}
	read := func() (shieldFile, error) {
		f, raw, err := openHosts(path)
		if err != nil {
			return shieldFile{}, err
		}
		defer f.Close()
		return shieldParse(raw)
	}
	c := &controls{store: store, historyFile: filepath.Join(dir, "undo.json")}
	shield := &shieldService{read: read, controls: c, apply: func(revision, mask string) error {
		return rewriteHosts(path, revision, mask)
	}}
	b := &basicProtection{c, shield}
	ctx := context.Background()
	before := b.run(ctx, basicRequest{Action: "status"})
	if before.Error != "" || before.Enabled || len(before.Items) != 4 {
		t.Fatalf("status: %+v", before)
	}
	applied := b.run(ctx, basicRequest{Action: "apply", Revision: before.Revision})
	if applied.Error != "" || !applied.Enabled || applied.Partial || applied.Domains != len(shieldRules) {
		t.Fatalf("apply: %+v", applied)
	}
	for _, s := range preferences {
		v, err := store.read(s)
		if err != nil || v != s.limited {
			t.Fatalf("setting %s=%v: %v", s.id, v, err)
		}
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1/api/privacy/audit", nil)
	req.Header.Set("Origin", "http://127.0.0.1")
	out := httptest.NewRecorder()
	shield.audit(out, req)
	var result struct {
		Source           string
		Active, Verified int
	}
	if json.Unmarshal(out.Body.Bytes(), &result) != nil || result.Source != "hosts" || result.Active != len(shieldRules) || result.Verified != result.Active {
		t.Fatal(out.Body.String())
	}
	if reason := b.turnOffForExit(ctx); reason != "" {
		t.Fatal("exit:", reason)
	}
	after := b.run(ctx, basicRequest{Action: "status"})
	if after.Enabled || after.Error != "" || after.Revision != before.Revision || !fileMatches(path, custom) {
		t.Fatalf("restore: %+v", after)
	}
	if got, err := store.read(preferences[0]); err != nil || got != 1 {
		t.Fatal(got, err)
	}
	for _, s := range preferences[1:] {
		if v, err := store.read(s); err != nil || v != absentValue {
			t.Fatalf("explicit value left for %s", s.id)
		}
	}
}

func TestDarwinHostsRefuseUnsafeTargets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	original := []byte("# existing user line\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	mask, err := shieldMask([]string{shieldRules[0].Host})
	if err != nil {
		t.Fatal(err)
	}
	if err := rewriteHosts(path, strings.Repeat("0", 64), mask); err != errConflict {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".symlink"); err != nil {
		t.Fatal(err)
	}
	if err := rewriteHosts(path+".symlink", shieldDigest(original), mask); err != errDenied {
		t.Fatal(err)
	}
	running, _, err := accessHosts(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := rewriteHosts(path, shieldDigest(original), mask); err != errConflict {
		t.Fatal(err)
	}
	running.Close()
	if err := os.Link(path, path+".hardlink"); err != nil {
		t.Fatal(err)
	}
	if err := rewriteHosts(path, shieldDigest(original), mask); err != errDenied {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, original) {
		t.Fatal("modified original")
	}
}

func TestDarwinTCPPrivacy(t *testing.T) {
	input := "p34\ncBrowser\nn127.0.0.1:12->1.1.1.1:443\nn10.0.0.1:12->192.168.1.3:80\np35\ncBrowser\nn[::1]:12->[2606:4700:4700::1111]:443\np36\ncPrivate\nn[::1]:2->[::1]:4\n"
	report, err := visibleConnections([]byte(input))
	if err != nil || len(report.Apps) != 1 || report.Apps[0].Count != 2 || report.Apps[0].Name != "Browser" || !report.Partial {
		t.Fatal(report, err)
	}
	if strings.Contains(fmt.Sprint(report), "1.1.1.1") {
		t.Fatal("leaked network address")
	}
}

func TestDarwinAuthorizationDialogCompiles(t *testing.T) {
	// Compile the actual AppleScript without ever requesting authorization.
	if output, err := exec.Command("/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), "filter.scpt"), "-e", authorizeFilter).CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
}

func TestDarwinCatalogueReadable(t *testing.T) {
	store := macStore{}
	for _, spec := range macPreferences {
		if _, err := store.read(spec); err != nil {
			t.Log(spec.id, "managed or unsupported")
		}
	}
	file, err := readSystemShield()
	if err != nil {
		t.Fatal("reading system hosts without elevation", err)
	}
	if len(file.view.Rules) == 0 {
		t.Fatal("missing catalogue")
	}
}
