package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginUserChoice(t *testing.T) {
	command := loginCommand(`C:\Мой софт\Shifrus.exe`)
	if command != `"C:\Мой софт\Shifrus.exe" --tray` {
		t.Fatal(command)
	}
	var value string
	writes := 0
	p := loginPreference{command: command, marker: filepath.Join(t.TempDir(), "login.json"),
		read: func() (string, error) { return value, nil }, replace: func(from, to string) error {
			if from != value {
				t.Fatal("invalid starting command")
			}
			value = to
			writes++
			return nil
		}}
	if x := p.run("status"); x.Enabled || x.Error != "" || writes != 0 {
		t.Fatal(x)
	}
	if x := p.run("first"); !x.Enabled || x.Error != "" || writes != 1 {
		t.Fatal(x)
	}
	if x := p.run("first"); !x.Enabled || writes != 1 {
		t.Fatal(x)
	}
	if x := p.run("disable"); x.Enabled || x.Error != "" || writes != 2 {
		t.Fatal(x)
	}
	if x := p.run("first"); x.Enabled || writes != 2 {
		t.Fatal(x)
	}
	if x := p.run("enable"); !x.Enabled || writes != 3 {
		t.Fatal(x)
	}
	value = ""
	if x := p.run("first"); x.Enabled || writes != 3 {
		t.Fatal(x)
	}
	value = command
	p.command = loginCommand(`D:\Other\Shifrus.exe`)
	if x := p.run("first"); x.Enabled || x.Error != "moved" || writes != 3 {
		t.Fatal(x)
	}
	if x := p.run("enable"); !x.Enabled || x.Error != "" || writes != 4 {
		t.Fatal(x)
	}
	value = "not ours"
	for _, action := range []string{"disable", "enable", "first"} {
		if x := p.run(action); x.Error != "conflict" || writes != 4 {
			t.Fatal(x)
		}
	}
}
func TestLoginCommandBoundaries(t *testing.T) {
	for _, path := range []string{"", `\\remote\bin\Shifrus.exe`, "s.exe", `C:\a.exe" --arg "x.exe`, `C:\s.cmd`, `C:\` + strings.Repeat("x", 280) + ".exe"} {
		if loginCommand(path) != "" {
			t.Fatal("invalid executable")
		}
	}
}
func TestLoginNoRequestCanSupplyCommand(t *testing.T) {
	l := &loginPreference{}
	for _, body := range []string{`{"action":"first"}`, `{"action":"enable","exe":"abc"}`, `{"action":"enable"}{}`} {
		r := httptest.NewRequest("POST", "http://localhost/api/login", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://localhost")
		w := httptest.NewRecorder()
		l.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
func TestFirefoxSessionLifetime(t *testing.T) {
	b := newFirefoxBridge()
	if b.sessionOpen() {
		t.Fatal("unexpected session")
	}
	stop := beginFirefoxSession()
	defer stop()
	if !b.sessionOpen() {
		t.Fatal("not active")
	}
	stop()
	if b.sessionOpen() {
		t.Fatal("session after exit")
	}
}
