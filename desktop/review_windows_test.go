package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

type reviewTransport func(*http.Request) (*http.Response, error)

func (f reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reviewPost(h http.Handler, body string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "http://local/api/privacy/review", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://local")
	h.ServeHTTP(rr, req)
	return rr
}
func TestReviewLocalNoUpload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Образец файла.bin")
	if e := os.WriteFile(file, []byte("example"), 0600); e != nil {
		t.Fatal(e)
	}
	calls := 0
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("example")))
	key := strings.Repeat("b", 64)
	client := &http.Client{Transport: reviewTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.String() != "https://www.virustotal.com/api/v3/files/"+hash || req.Body != nil || req.Header.Get("x-apikey") != key {
			t.Fatal("unexpected disclosure")
		}
		body := fmt.Sprintf(`{"data":{"id":"%s","attributes":{"names":["SECRET"],"last_analysis_date":1700000000,"last_analysis_stats":{"malicious":2,"undetected":64,"timeout":1}}}}`, hash)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	s := &fileReview{picker: func(bool) (string, error) { return file, nil }, client: client, key: key}
	defer s.clear()
	for _, bad := range []string{`{"action":"choose","path":"secret"}`, `{"action":"choose"}{}`, `{"action":"upload"}`} {
		if reviewPost(s, bad).Code != 400 {
			t.Fatal("bad request accepted")
		}
	}
	w := reviewPost(s, `{"action":"choose"}`)
	var card fileCard
	if json.Unmarshal(w.Body.Bytes(), &card) != nil || card.Hash != hash || card.Size != 7 || card.Token == "" || card.Name != filepath.Base(file) || strings.Contains(w.Body.String(), key) || calls != 0 {
		t.Fatal(w.Body)
	}
	if !strings.Contains(reviewPost(s, `{"action":"lookup","token":"stale"}`).Body.String(), "changed") || calls != 0 {
		t.Fatal("stale selection")
	}
	req := fmt.Sprintf(`{"action":"lookup","token":"%s"}`, card.Token)
	for i := 0; i < 4; i++ {
		result := reviewPost(s, req).Body.String()
		if !strings.Contains(result, `"malicious":2`) || strings.Contains(result, "SECRET") || strings.Contains(result, key) {
			t.Fatal(result)
		}
	}
	if !strings.Contains(reviewPost(s, req).Body.String(), "quota") || calls != 4 {
		t.Fatal("quota")
	}
	if e := os.WriteFile(file, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(reviewPost(s, req).Body.String(), "changed") || calls != 4 {
		t.Fatal("file replacement")
	}
}
func TestReviewFullHashAndCancellation(t *testing.T) {
	f, e := os.CreateTemp(t.TempDir(), "large")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if _, e = f.WriteAt([]byte{1}, maxPortableSize); e != nil {
		t.Fatal(e)
	}
	truncated, e := fingerprintOf(f)
	if e != nil {
		t.Fatal(e)
	}
	actual, e := digestFile(context.Background(), f)
	if e != nil || !validDigest(actual) || actual == fmt.Sprintf("%x", truncated) {
		t.Fatal("did not hash the entire file", e)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e = digestFile(ctx, f); e != context.Canceled {
		t.Fatal("not cancelled")
	}
}
func TestReviewUntrustedResponses(t *testing.T) {
	key := strings.Repeat("a", 64)
	for code, want := range map[int]string{301: "network", 401: "key", 403: "key", 404: "unknown", 429: "quota", 500: "network", 200: "response"} {
		client := &http.Client{Transport: reviewTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"data":{"id":"different"}}`))}, nil
		})}
		if _, err := lookupVT(context.Background(), client, key, key); err == nil || err.Error() != want {
			t.Fatal(code, err)
		}
	}
	s := &fileReview{}
	defer s.clear()
	if !strings.Contains(reviewPost(s, `{"action":"dropped","hash":"../../private"}`).Body.String(), "file") {
		t.Fatal("unsafe path")
	}
	if w := reviewPost(s, `{"action":"dropped","hash":"`+key+`"}`); w.Code != 200 || s.choice.path != "" || s.choice.card.Token == "" {
		t.Fatal("drop selection")
	}
	if !strings.Contains(reviewPost(s, `{"action":"defender","token":"`+s.choice.card.Token+`"}`).Body.String(), "file") {
		t.Fatal("no native selection")
	}
}
func TestReviewTCPPrivacy(t *testing.T) {
	m := newConnectionMonitor()
	path := `C:\private\utility.exe`
	m.snapshot = func() (map[string]int, bool, error) { return map[string]int{path: 2}, false, nil }
	w := reviewPost(m, `{"action":"start"}`)
	var data netView
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || strings.Contains(w.Body.String(), "private") || !data.Watching || len(data.New) != 0 || len(data.Apps) != 1 {
		t.Fatal(w.Body)
	}
	token := data.Apps[0].Token
	if m.resolve(token) != path || m.resolve("bad") != "" {
		t.Fatal("snapshot selection")
	}
	m.expires = time.Now().Add(-time.Minute)
	if m.resolve(token) != "" {
		t.Fatal("expired")
	}
	if m.note(map[string]int{path: 2, "new.exe": 1}, false) != 1 || m.note(map[string]int{"new.exe": 1}, false) != 0 {
		t.Fatal("duplicate")
	}
	reviewPost(m, `{"action":"stop"}`)
	if m.seen != nil || m.recent != nil || m.paths != nil {
		t.Fatal("monitor retained data")
	}
}
func TestReviewStartupChanges(t *testing.T) {
	old := map[string]startupEntry{"A": {Name: "A"}, "B": {Name: "B"}}
	next := map[string]startupEntry{"B": {Name: "B", digest: sha256.Sum256([]byte("private"))}, "C": {Name: "C"}}
	got := startupDiff(old, next, false)
	if len(got) != 3 || got[0].Change != "removed" || got[1].Change != "changed" || got[2].Change != "new" {
		t.Fatal(got)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "digest") || len(startupDiff(old, next, true)) != 2 {
		t.Fatal("partial data")
	}
}
func TestReviewSignature(t *testing.T) {
	f, err := lockedReviewFile(kernelAPI.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	status, signer := reviewSignature(f)
	t.Log("Windows system DLL", status, signer)
	if status == "valid" && signer == "" {
		t.Fatal("no signer")
	}
	if status == "invalid" {
		t.Fatal("unexpected trust error")
	}
}

func TestReviewStartupReadIsolated(t *testing.T) {
	b := fixtureFirefox(t)
	if status := b.action("register"); !status.Registered {
		t.Fatal(status)
	}
	var k syscall.Handle
	if err := syscall.RegOpenKeyEx(b.root, syscall.StringToUTF16Ptr(b.regPath()), 0, syscall.KEY_SET_VALUE|syscall.KEY_WOW64_32KEY, &k); err != nil {
		t.Fatal(err)
	}
	defer syscall.RegCloseKey(k)
	update := func(data string) map[string]startupEntry {
		n := syscall.StringToUTF16Ptr("QA Entry")
		command := syscall.StringToUTF16(data)
		if rc, _, _ := setRegistryValue.Call(uintptr(k), uintptr(unsafe.Pointer(n)), 0, syscall.REG_SZ, uintptr(unsafe.Pointer(&command[0])), uintptr(len(command)*2)); rc != 0 {
			t.Fatal(rc)
		}
		items := map[string]startupEntry{}
		if !startupValues(b.root, syscall.KEY_WOW64_32KEY, b.regPath(), "fixture", items) {
			t.Fatal("enum")
		}
		return items
	}
	a := update("secret original")
	b2 := update("secret changed")
	list := startupDiff(a, b2, false)
	raw, _ := json.Marshal(list)
	if len(list) != 2 || list[0].Name != "QA Entry" || list[0].Change != "changed" || strings.Contains(string(raw), "secret") {
		t.Fatal(string(raw))
	}
}
func TestReviewDefenderPreflight(t *testing.T) {
	path := filepath.Join(reviewFolder(0x26), "Windows Defender", "MpCmdRun.exe")
	if _, e := os.Stat(path); os.IsNotExist(e) {
		t.Skip("Defender not installed")
	}
	f, e := lockedReviewFile(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	status, publisher := reviewSignature(f)
	t.Log("Defender CLI, verified without launching", status, publisher)
	if status == "invalid" {
		t.Fatal("Defender binary did not verify")
	}
}

func TestReviewProtectionStatus(t *testing.T) {
	for _, tt := range []struct {
		hr    uintptr
		value uint32
		want  string
	}{{0, 0, "good"}, {0, 1, "unmonitored"}, {0, 2, "poor"}, {0, 3, "snoozed"}, {0, 9, "unknown"}, {1, 2, "unknown"}, {1, 0, "unknown"}, {0x80070005, 0, "unknown"}} {
		if healthLabel(tt.hr, tt.value) != tt.want {
			t.Fatal(tt)
		}
	}
	var state protectionSnapshot
	if json.Unmarshal(reviewPost(&fileReview{}, `{"action":"health"}`).Body.Bytes(), &state) != nil || state.Antivirus == "" || state.Firewall == "" || state.Defender == "" {
		t.Fatal(state)
	}
	t.Logf("Windows status %+v", state)
	if state.Defender == "stopped" {
		path := filepath.Join(t.TempDir(), "sample.txt")
		if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
			t.Fatal(err)
		}
		s := &fileReview{picker: func(bool) (string, error) { return path, nil }}
		defer s.clear()
		reviewPost(s, `{"action":"choose"}`)
		if !strings.Contains(reviewPost(s, `{"action":"defender","token":"`+s.choice.card.Token+`"}`).Body.String(), "unavailable") {
			t.Fatal("stopped service")
		}
	}
}

func TestReviewAMSI(t *testing.T) {
	for _, tt := range []struct {
		hr    uintptr
		value uint32
		want  string
	}{{0, 0, "noSignal"}, {0, 1, "noSignal"}, {0, 2, "inconclusive"}, {0, 16384, "blocked"}, {0, 20479, "blocked"}, {0, 20480, "inconclusive"}, {0, 32768, "detected"}, {0, ^uint32(0), "unavailable"}, {1, 0, "unavailable"}, {0x80070005, 32768, "unavailable"}} {
		if amsiLabel(tt.hr, tt.value) != tt.want {
			t.Fatal(tt)
		}
	}
	if amsiCheck(nil, 0) != "size" || amsiCheck(nil, amsiMaxSize+1) != "size" {
		t.Fatal("size limits")
	}
	s := &fileReview{}
	defer s.clear()
	reviewPost(s, `{"action":"dropped","hash":"`+strings.Repeat("a", 64)+`"}`)
	if !strings.Contains(reviewPost(s, `{"action":"amsi","token":"`+s.choice.card.Token+`"}`).Body.String(), "file") {
		t.Fatal("no native file")
	}
}
func TestReviewRequestBoundaries(t *testing.T) {
	s := &fileReview{}
	defer s.clear()
	for _, body := range []string{`{"action":"choose","path":"untrusted"}`, `{"action":"health"}{}`, strings.Repeat(" ", 2049) + `{}`} {
		if reviewPost(s, body).Code != 400 {
			t.Fatal("unexpected request accepted")
		}
	}
	for _, bad := range []string{"origin", "method", "query", "content"} {
		r := httptest.NewRequest("POST", "http://local/api/privacy/review", strings.NewReader(`{"action":"health"}`))
		r.Header.Set("Origin", "http://local")
		r.Header.Set("Content-Type", "application/json")
		switch bad {
		case "origin":
			r.Header.Set("Origin", "http://example.com")
		case "method":
			r.Method = "GET"
		case "query":
			r.URL.RawQuery = "test"
		case "content":
			r.Header.Set("Content-Type", "text/plain")
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(bad)
		}
	}
	key := strings.Repeat("a", 64)
	for _, bad := range []string{"", key + "a", key[1:], key[1:] + "z"} {
		if !strings.Contains(reviewPost(s, `{"action":"setKey","key":"`+bad+`"}`).Body.String(), `"error":"key"`) || s.key != "" {
			t.Fatal("key validation")
		}
	}
	reviewPost(s, `{"action":"dropped","hash":"`+key+`"}`)
	token := s.choice.card.Token
	reviewPost(s, `{"action":"clear","token":"`+token+`"}`)
	for _, action := range []string{"amsi", "defender", "lookup", "report"} {
		if !strings.Contains(reviewPost(s, `{"action":"`+action+`","token":"`+token+`"}`).Body.String(), "changed") {
			t.Fatal(action)
		}
	}
}

func TestReviewTemporaryVault(t *testing.T) {
	if os.Getenv("SHIFRUS_TEST_VAULT") != "1" {
		t.Skip("optional Windows vault round trip")
	}
	id, err := generateSecretHex(24)
	if err != nil {
		t.Fatal(err)
	}
	target := "Shifrus:QA:" + id
	key := strings.Repeat("c", 64)
	if err = storeVTKey(target, key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := storeVTKey(target, ""); e != nil {
			t.Error(e)
		}
	})
	if got, e := readVTKey(target); e != nil || got != key {
		t.Fatal("round trip failed", e)
	}
	if storeVTKey(target, "") != nil {
		t.Fatal("delete failed")
	}
	if _, e := readVTKey(target); e != syscall.Errno(1168) {
		t.Fatal("expected missing temporary key", e)
	}
}
