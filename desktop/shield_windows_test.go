package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestNativeHostsRoundTrip(t *testing.T) {
	for _, original := range [][]byte{[]byte("# do not edit\r\n192.0.2.9 example.test\r\n"), []byte("\xef\xbb\xbf# Пример"), nil} {
		dir := t.TempDir()
		path := filepath.Join(dir, "hosts")
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		id, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before := hostSecurity(t, path)
		names := []string{shieldRules[0].Host, shieldRules[1].Host}
		mask, _ := shieldMask(names)
		if err := rewriteHosts(path, shieldDigest(original), mask); err != nil {
			t.Fatalf("activate on copy: %v", err)
		}
		active, err := os.ReadFile(path)
		if err != nil || !bytes.HasPrefix(active, original) || !bytes.Contains(active, []byte(names[1])) {
			t.Fatal("missing block")
		}
		if err := rewriteHosts(path, shieldDigest(original), mask); err != errConflict {
			t.Fatal("stale revision")
		}
		allowed, _ := shieldMask(names[:1])
		if err := rewriteHosts(path, shieldDigest(active), allowed); err != nil {
			t.Fatal(err)
		}
		one, _ := os.ReadFile(path)
		if bytes.Contains(one, []byte(names[1])) {
			t.Fatal("exception failed")
		}
		disabled, _ := shieldMask(nil)
		if err := rewriteHosts(path, shieldDigest(one), disabled); err != nil {
			t.Fatal(err)
		}
		if !fileMatches(path, original) {
			t.Fatal("origin changed")
		}
		after, err := os.Stat(path)
		if err != nil || !os.SameFile(id, after) || !bytes.Equal(before, hostSecurity(t, path)) {
			t.Fatal("file identity/permissions changed")
		}
		files, _ := os.ReadDir(dir)
		if len(files) != 1 {
			t.Fatal("temporary files left")
		}
	}
}

func TestRefuseLinkAndReadOnlyHosts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	alias := filepath.Join(dir, "alias")
	data := []byte("# protected\n")
	mask, _ := shieldMask([]string{shieldRules[0].Host})
	if err := os.WriteFile(path, data, 0400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	if rewriteHosts(path, shieldDigest(data), mask) == nil {
		t.Fatal("read-only modified")
	}
	os.Chmod(path, 0600)
	if err := os.Link(path, alias); err != nil {
		t.Fatal(err)
	}
	if rewriteHosts(alias, shieldDigest(data), mask) == nil {
		t.Fatal("hardlink modified")
	}
	b, _ := os.ReadFile(path)
	if !bytes.Equal(b, data) {
		t.Fatal("changed")
	}
}

func TestStrictShieldCommand(t *testing.T) {
	rev := strings.Repeat("a", 64)
	mask, _ := shieldMask(nil)
	if !validShieldCommand([]string{rev, mask}) {
		t.Fatal("rejected valid input")
	}
	for _, args := range [][]string{nil, {rev, "bad"}, {rev, mask, "path"}, {rev + " ", mask}, {"missing", mask}, {rev, mask + ";cmd"}, {rev, strings.Repeat("ff", len(mask)/2)}} {
		if validShieldCommand(args) {
			t.Fatal("unexpected argument accepted")
		}
	}
}

func TestHostCopyFullList(t *testing.T) {
	if os.Getenv("SHIFRUS_TEST_HOSTCOPY") != "1" {
		t.Skip("opt in to testing a temporary copy")
	}
	f, original, err := openHosts(systemHosts())
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	if err = os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := shieldParse(original)
	if err != nil {
		t.Fatal(err)
	}
	selected := []string{}
	for _, r := range shieldRules {
		if !containsEntry(v.view.Existing, r.Host) {
			selected = append(selected, r.Host)
		}
	}
	encoded, _ := shieldMask(selected)
	off, _ := shieldMask(v.view.Active)
	if err = rewriteHosts(path, v.view.Revision, encoded); err != nil {
		t.Fatal(err)
	}
	active, _ := os.ReadFile(path)
	if err = rewriteHosts(path, shieldDigest(active), off); err != nil {
		t.Fatal(err)
	}
	if !fileMatches(path, original) || !fileMatches(systemHosts(), original) {
		t.Fatal("host copy did not roundtrip")
	}
}
func containsEntry(entries []string, h string) bool {
	for _, item := range entries {
		if h == item {
			return true
		}
	}
	return false
}

func hostSecurity(t *testing.T, path string) []byte {
	t.Helper()
	buf := make([]byte, 65536)
	name, _ := syscall.UTF16PtrFromString(path)
	var n uint32
	ok, _, err := registryLib.NewProc("GetFileSecurityW").Call(uintptr(unsafe.Pointer(name)), 7, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || n == 0 || n > uint32(len(buf)) {
		t.Fatal(err)
	}
	return buf[:n]
}

type interruptedHost struct {
	*os.File
	failure string
}

func (h *interruptedHost) WriteAt(b []byte, offset int64) (int, error) {
	if h.failure == "partial" {
		h.failure = ""
		return h.File.WriteAt(b[:len(b)/2], offset)
	}
	return h.File.WriteAt(b, offset)
}
func (h *interruptedHost) Sync() error {
	if h.failure == "flush" {
		h.failure = ""
		return os.ErrPermission
	}
	return h.File.Sync()
}
func (h *interruptedHost) ReadAt(buf []byte, pos int64) (int, error) {
	n, err := h.File.ReadAt(buf, pos)
	if h.failure == "verify" {
		h.failure = ""
		buf[0] ^= 1
	}
	return n, err
}
func TestRollbackAfterHostWriteFailure(t *testing.T) {
	for _, fail := range []string{"partial", "flush", "verify"} {
		t.Run(fail, func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "copy-*")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data := []byte("# original data\nline two")
			if _, err = f.Write(data); err != nil {
				t.Fatal(err)
			}
			if commitShieldTail(&interruptedHost{f, fail}, data, []byte("# original data\nreplacement..."), 16) != errDenied {
				t.Fatal("failed rollback")
			}
			got, err := os.ReadFile(f.Name())
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal("expected original")
			}
		})
	}
}

// Exercise the same writer as the tray with real file locking and the user's
// selection, but only on a disposable copy. No system path is ever writable.
func TestKeeperOnLocalCopy(t *testing.T) {
	if os.Getenv("SHIFRUS_TEST_HOSTCOPY") != "1" {
		t.Skip("requires an active filter, reads only the local installation")
	}
	h, err := newControls().load()
	if err != nil {
		t.Fatal(err)
	}
	live, original, err := openHosts(systemHosts())
	if err != nil {
		t.Fatal(err)
	}
	live.Close()
	source, err := shieldParse(original)
	if err != nil {
		t.Fatal(err)
	}
	if !h.switchEnabled() || len(source.view.Active) == 0 || h.QuickFilter != selectedDigest(source.view.Active) {
		t.Skip("no active owned block")
	}
	b, f := fixtureBasic(t)
	if err := b.controls.save(h); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if !fileMatches(systemHosts(), original) {
			t.Fatal("live file changed")
		}
	}()
	b.shield.read = func() (shieldFile, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return shieldFile{}, err
		}
		return shieldParse(data)
	}
	writer := func(rev, mask string) error { return rewriteHosts(path, rev, mask) }
	before := stepBasic(b, "status", basicView{})
	k := &filterKeeper{gate: &exitGate{}, basic: b, write: writer}
	if result := k.check(t.Context()); result != "" {
		t.Fatal(result)
	}
	out, err := b.shield.read()
	if err != nil || len(out.view.Active) != len(source.view.Active)+before.Pending || !bytes.Equal(out.user, source.user) || f.prompts+f.writes != 0 {
		t.Fatal("native upgrade mismatch", err)
	}
	if after := stepBasic(b, "status", basicView{}); after.Pending != 0 {
		t.Fatal("pending after migration")
	}
	t.Logf("old=%d added=%d total=%d", len(source.view.Active), before.Pending, len(out.view.Active))
	// Users' preferences are never involved in the filter-only rollback.
	prev, err := shieldMask(source.view.Active)
	if err != nil {
		t.Fatal(err)
	}
	if err = writer(out.view.Revision, prev); err != nil || !fileMatches(path, original) {
		t.Fatal("restore original on temporary file", err)
	}
}
