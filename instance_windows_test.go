//go:build windows

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWindowsSingleInstance(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	if filepath.Dir(instanceFilePath()) != filepath.Join(root, "shifrus") {
		t.Fatal("test profile must be isolated")
	}
	release, err := claimUI()
	if err != nil || release == nil {
		t.Fatalf("first launch: %v", err)
	}
	t.Cleanup(func() {
		if release != nil {
			release()
		}
	})

	var opens atomic.Int32
	var restarting atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-App-Token") != "test-token" {
			http.Error(w, "bad token", 401)
			return
		}
		switch r.URL.Path {
		case "/api/state":
			if restarting.Load() {
				fmt.Fprint(w, `{"updateStatus":"restarting"}`)
			} else {
				fmt.Fprint(w, `{}`)
			}
		case "/api/open-ui":
			if r.Method != http.MethodPost {
				http.Error(w, "bad method", 405)
				return
			}
			opens.Add(1)
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	// The second instance can start before the first writes instance.json.
	done := make(chan error, 1)
	go func() {
		next, err := claimUI()
		if next != nil {
			next()
			err = fmt.Errorf("two instances own the UI")
		}
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("did not wait for existing process: %v", err)
	case <-time.After(140 * time.Millisecond):
	}
	if err := writeInstanceFile(srv.URL, "test-token"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || opens.Load() != 1 {
		t.Fatalf("reopen: %v, requests %d", err, opens.Load())
	}
	restarting.Store(true)
	if preflightUI() || opens.Load() != 1 {
		t.Fatal("updater relaunched a closing window")
	}
	if err := os.Remove(instanceFilePath()); err != nil {
		t.Fatal(err)
	}
	release()
	release = nil
	next, err := claimUI()
	if err != nil || next == nil {
		t.Fatalf("restart: %v", err)
	}
	next()
}
