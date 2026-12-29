//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func firefoxProcessFixture(dir string) *firefoxBridge {
	return &firefoxBridge{manifest: filepath.Join(dir, firefoxHostName+".json"), exe: filepath.Join(dir, "Shifrus.exe"), generation: 1}
}

func TestFirefoxRepairMissingCache(t *testing.T) {
	b := fixtureFirefox(t)
	if !b.action("register").Registered {
		t.Fatal("initial registration")
	}
	if err := os.Remove(b.manifest); err != nil {
		t.Fatal(err)
	}
	if got := b.action("status"); !got.Stale || got.Registered || got.Error != "" {
		t.Fatal(got)
	}
	if _, err := os.Stat(b.manifest); !os.IsNotExist(err) {
		t.Fatal("status repaired without confirmation")
	}
	if got := b.action("register"); !got.Registered || got.Error != "" || !b.current() {
		t.Fatal(got)
	}
	if got := b.action("remove"); got != (firefoxStatus{}) {
		t.Fatal(got)
	}
}
