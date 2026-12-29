package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacLoginExplicitAndReversible(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "Library"), 0700); err != nil {
		t.Fatal(err)
	}
	pref := &loginPreference{home: home, exe: "/Applications/Work & Tools/Shifrus.app/Contents/MacOS/shifrus"}
	path := filepath.Join(home, "Library", "LaunchAgents", macLoginLabel+".plist")
	if got := pref.run("status"); got.Enabled || got.Error != "" {
		t.Fatal(got)
	}
	if got := pref.run("first"); got.Enabled || got.Error != "invalid" {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("status changed files")
	}
	for _, action := range []string{"enable", "status", "enable"} {
		if got := pref.run(action); !got.Enabled || got.Error != "" {
			t.Fatalf("%s: %+v", action, got)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("Work &amp; Tools")) || !bytes.Contains(data, []byte("<string>--tray</string>")) {
		t.Fatal("invalid launch arguments", err)
	}
	if out, err := exec.Command("/usr/bin/plutil", "-lint", path).CombinedOutput(); err != nil {
		t.Fatalf("bad plist %v %s", err, out)
	}
	if got := pref.run("disable"); got.Enabled || got.Error != "" {
		t.Fatal(got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("login item retained")
	}
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := pref.run("disable"); got.Error != "conflict" {
		t.Fatal(got)
	}
	if got := pref.run("enable"); got.Error != "conflict" {
		t.Fatal(got)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "external" {
		t.Fatal("overwrote unexpected file")
	}
}

func TestMacLoginRejectsRedirectsAndInvalidRequests(t *testing.T) {
	for _, path := range []string{"shifrus", "/Volumes/USB/Shifrus.app/Contents/MacOS/shifrus", "/private/tmp/Shifrus.app/Contents/MacOS/shifrus"} {
		if macLoginDocument(path) != nil {
			t.Fatal("temporary or invalid executable accepted")
		}
	}
	home := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(home, "Library")); err != nil {
		t.Fatal(err)
	}
	pref := &loginPreference{home: home, exe: "/Applications/Shifrus.app/Contents/MacOS/shifrus"}
	if got := pref.run("enable"); got.Error != "location" {
		t.Fatal(got)
	}
	for _, body := range []string{"{}", "{\"action\":\"first\"}", "{\"action\":\"enable\",\"path\":\"other\"}"} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/login", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1")
		w := httptest.NewRecorder()
		pref.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("unexpected status %d", w.Code)
		}
	}
}
