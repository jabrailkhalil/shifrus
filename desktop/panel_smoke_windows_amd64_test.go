package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPanelSystemWebViewOnly(t *testing.T) {
	programs := filepath.Join("C:\\", "Program Files (x86)")
	process := filepath.Join(programs, "Microsoft", "EdgeWebView", "Application", "145.0.0.0", "msedgewebview2.exe")
	if !runtimeUnderProgramFiles(process, programs) {
		t.Fatal("system runtime refused")
	}
	for _, other := range []string{filepath.Join(t.TempDir(), "msedgewebview2.exe"),
		strings.Replace(process, "Application", "Application2", 1),
		filepath.Join(filepath.Dir(process), "msedge.exe"), "msedgewebview2.exe"} {
		if runtimeUnderProgramFiles(other, programs) {
			t.Fatalf("untrusted runtime %s", other)
		}
	}
}

func TestPanelSmokeIsolation(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "test")
	if err := os.Mkdir(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	for _, k := range []string{"WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", "WEBVIEW2_USER_DATA_FOLDER", "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"} {
		t.Setenv(k, "")
	}
	t.Setenv("RUNNER_TEMP", root)
	t.Setenv("APPDATA", cwd)
	t.Setenv("LOCALAPPDATA", cwd)
	if err := validatePanelSmoke(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", filepath.Dir(root))
	if validatePanelSmoke() == nil {
		t.Fatal("accepted a real profile outside test root")
	}
}

func TestPanelSmokeProbeDoesNotClickProtection(t *testing.T) {
	mux := http.NewServeMux()
	page := addPanelSmokeProbe(mux, []byte("<head></head><body></body>"))
	if !bytes.Contains(page, []byte("/panel-smoke.js")) {
		t.Fatal("missing probe")
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/panel-smoke.js", nil))
	probe := recorder.Body.String()
	if recorder.Code != 200 || !strings.Contains(probe, "data.ready") ||
		strings.Count(probe, ".click()") != 1 || !strings.Contains(probe, "getElementById(\"pcButton\").click()") ||
		!strings.Contains(probe, "unhandledrejection") {
		t.Fatal("unexpected browser actions")
	}
}
