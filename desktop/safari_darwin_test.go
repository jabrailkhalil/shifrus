package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestSafariFixedLaunchOnly(t *testing.T) {
	const origin = "http://127.0.0.1:7010"
	const route = "/api/privacy/safari"
	for _, tc := range []struct {
		method, source, query, body string
		failed                      bool
		status                      int
	}{
		{"GET", origin, "", "", false, 405},
		{"POST", "", "", "", false, 400},
		{"POST", origin, "?url=ignored", "", false, 400},
		{"POST", origin, "", "{}", false, 400},
		{"POST", origin, "", "", false, 204},
		{"POST", origin, "", "", true, 503},
	} {
		calls := 0
		handler := safariAction(func(cmd *exec.Cmd) error {
			calls++
			want := []string{"/usr/bin/open", "-b", "com.apple.Safari"}
			if cmd.Path != want[0] || !slices.Equal(cmd.Args, want) {
				t.Fatal(cmd.Args)
			}
			if tc.failed {
				return errors.New("private detail")
			}
			return nil // Never start a browser from a test.
		})
		r := httptest.NewRequest(tc.method, origin+route+tc.query, strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.source)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private detail") {
			t.Fatalf("%+v: %s", tc, w.Body.String())
		}
		if calls > 1 || (calls == 1) != (tc.status == http.StatusNoContent || tc.failed) {
			t.Fatalf("%+v: unexpected launch count %d", tc, calls)
		}
	}
}
