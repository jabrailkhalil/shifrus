//go:build darwin && cgo

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacLockAndReopen(t *testing.T) {
	profile := t.TempDir()
	first, err := macLock(profile)
	if err != nil || first == nil {
		t.Fatal("initial lock", err)
	}
	defer first()
	if second, err := macLock(profile); err != nil || second != nil {
		t.Fatal("duplicate UI accepted", err)
	}
	first()
	after, err := macLock(profile)
	if err != nil || after == nil {
		t.Fatal("stale file prevented restart", err)
	}
	after()
	other := t.TempDir()
	if err := os.Symlink(filepath.Join(profile, "ui.lock"), filepath.Join(other, "ui.lock")); err != nil {
		t.Fatal(err)
	}
	if release, err := macLock(other); err == nil || release != nil {
		t.Fatal("followed symlink")
	}
}
