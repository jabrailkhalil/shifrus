package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestClosedEnvironment(t *testing.T) {
	t.Setenv("UNRELATED_TEST", "must-not-be-passed")
	raw := privateEnvironment(`C:\Shifrus\Session`)
	if raw[len(raw)-2] != 0 || raw[len(raw)-1] != 0 || strings.Contains(string(utf16.Decode(raw)), "must-not-be-passed") {
		t.Fatal("environment")
	}
}
func TestRejectFiles(t *testing.T) {
	tmp := t.TempDir()
	exe := filepath.Join(tmp, "dummy.exe")
	if err := os.WriteFile(exe, make([]byte, 128), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"fake.exe", `\\host\share\app.exe`, `C:\..\app.exe`, `C:\folder\app:other.exe`, exe} {
		f, err := portableSource(path)
		if err == nil {
			f.Close()
			t.Fatal("accepted invalid file")
		}
	}
	if err := os.WriteFile(exe+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600); err != nil {
		t.Skip("no zone stream support")
	}
	if _, err := portableSource(exe); !errors.Is(err, errDownloaded) {
		t.Fatal("did not preserve internet warning", err)
	}
}

// Integration uses only a local, self-built probe and a private canary, never
// an installed user program. It creates and then removes a Windows profile.
func TestNativeOfflineSession(t *testing.T) {
	if os.Getenv("SHIFRUS_TEST_CONTAINER") != "1" {
		t.Skip("set SHIFRUS_TEST_CONTAINER=1 to run the Windows integration")
	}
	t.Setenv("SHIFRUS_PRIVATE_TEST_CANARY", "parent-only")
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "canary")
	if err = os.WriteFile(marker, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "Privacy check.exe")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-H=windowsgui '-X=main.marker="+marker+"' -X=main.listener="+ln.Addr().String(), "-o", path, "./testdata/portable-check")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	f, err := portableSource(path)
	if err != nil {
		t.Fatal("source", err)
	}
	defer f.Close()
	var p temporaryProfile
	defer func() {
		if err := p.dispose(); err != nil {
			t.Fatal(err)
		}
		if p.root != "" {
			if _, err := os.Stat(p.root); !os.IsNotExist(err) {
				t.Error("profile still exists")
			}
		}
	}()
	if err := p.prepare(); err != nil {
		t.Fatal("profile", err)
	}
	staged, err := p.stage(f)
	if err != nil {
		t.Fatal("stage", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ok := false
	code, err := containedProcess(ctx, staged, &p, func() { ok = true })
	if err != nil || !ok || code != 0 {
		t.Fatalf("ran=%v exit=%d (0x%x) err=%v", ok, code, code, err)
	}
	// Test the same fixture through the pick, confirm, replay and stop flows.
	s := &privacyTools{phase: "idle", ctx: ctx, picker: func(bool) (string, error) { return path, nil }}
	choice := s.choose(true)
	if choice.Phase != "confirm" || s.action("start", choice.Ticket).Phase != "starting" {
		t.Fatal("choose")
	}
	running := waitPhase(t, s, "running")
	if running.Ticket == "" || s.action("stop", choice.Ticket).Phase != "expired" {
		t.Fatal("invalid stop")
	}
	if s.action("stop", running.Ticket).Phase != "stopping" {
		t.Fatal("stop")
	}
	waitPhase(t, s, "stopped")
	if s.action("stop", running.Ticket).Phase != "expired" {
		t.Fatal("replay stop")
	}
	choice = s.choose(false)
	s.action("start", choice.Ticket)
	waitPhase(t, s, "completed")
}
