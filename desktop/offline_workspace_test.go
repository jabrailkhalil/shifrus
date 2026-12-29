package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceSharesOnlyFreshInput(t *testing.T) {
	// The hosted Windows runner uses an 8.3 alias for TEMP. Exercise the
	// same canonical application-data directory that the launcher requires.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "Тест & Example")
	dir, err := createWorkspace(base)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(dir, "Shifrus-Offline.wsb"))
	if err != nil {
		t.Fatal(err)
	}
	var config sandboxConfig
	if xml.Unmarshal(file, &config) != nil {
		t.Fatal("invalid xml")
	}
	if !config.Share.ReadOnly || config.Share.Host != filepath.Join(dir, "Input") || strings.Contains(string(file), "LogonCommand") {
		t.Fatal(config)
	}
	for _, value := range []string{config.GPU, config.Audio, config.Camera, config.Printer, config.Clipboard, config.Network} {
		if value != "Disable" {
			t.Fatal(config)
		}
	}
	children, err := os.ReadDir(config.Share.Host)
	if err != nil || len(children) != 0 {
		t.Fatal("input not empty")
	}
	second, err := createWorkspace(base)
	if err != nil || dir == second {
		t.Fatal("sessions should never reuse a share", err)
	}
	if _, err := createWorkspace("../outside"); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err := createWorkspace(filepath.Join(base, "%TEMP%")); err == nil {
		t.Fatal("environment expansion permitted")
	}
}
