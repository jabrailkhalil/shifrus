package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		cand string
		cur  string
		want bool
	}{
		{"v1.1.3", "v1.1.2", true},
		{"1.2.0", "1.1.9", true},
		{"v2.0.0", "1.9.9", true},
		{"v1.1.2", "v1.1.2", false},
		{"v1.1.1", "v1.1.2", false},
		{"v1.2.0-beta.1", "v1.1.2", false},
		{"v1.1.3", "dev", false},
		{"dev", "v1.1.2", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.cand, tc.cur); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}

func TestUnconfiguredBuildHasNoTrustAnchor(t *testing.T) {
	if PublicKeyBase64 == "" {
		if _, err := PublicKey(); err == nil {
			t.Fatal("unconfigured signing key accepted")
		}
		return
	}
	if p, err := PublicKey(); err != nil || len(p) != ed25519.PublicKeySize {
		t.Fatal("invalid signing key")
	}
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func TestCheckLatestAndDownloadVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	assetName, err := AssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skipf("unsupported platform for test: %v", err)
	}

	assetContent := []byte("signed-release-binary-payload-v1.2.0")
	sum := sha256.Sum256(assetContent)
	checksums := []byte(fmt.Sprintf("# Shifrus v1.2.0\n%s  %s\n", hex.EncodeToString(sum[:]), assetName))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, checksums))

	var tamperSig bool
	var tamperAsset bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Header().Set("Location", "https://github.com/jabrailkhalil/shifrus/releases/tag/v1.2.0")
			w.WriteHeader(http.StatusFound)
		case "/releases/download/v1.2.0/checksums.txt":
			_, _ = w.Write(checksums)
		case "/releases/download/v1.2.0/checksums.txt.sig":
			if tamperSig {
				_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))))
				return
			}
			_, _ = w.Write([]byte(sig + "\n"))
		case "/releases/download/v1.2.0/" + assetName:
			if tamperAsset {
				_, _ = w.Write([]byte("corrupted-payload"))
				return
			}
			_, _ = w.Write(assetContent)
		default:
			http.NotFound(w, r)
		}
	})

	u := &Updater{
		BaseURL:   "https://example.invalid",
		PublicKey: pub,
		Client:    &http.Client{Transport: handlerRoundTripper{handler: handler}},
	}

	tag, avail, err := u.CheckLatest(context.Background(), "1.1.2")
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}
	if !avail || tag != "v1.2.0" {
		t.Fatalf("CheckLatest = (%q, %v), want (v1.2.0, true)", tag, avail)
	}

	_, availSame, err := u.CheckLatest(context.Background(), "v1.2.0")
	if err != nil || availSame {
		t.Fatalf("CheckLatest same version = (%v, %v), want (false, nil)", availSame, err)
	}

	tmpDir := t.TempDir()
	path, gotName, err := u.DownloadAndVerify(context.Background(), "v1.2.0", tmpDir)
	if err != nil {
		t.Fatalf("DownloadAndVerify valid: %v", err)
	}
	if gotName != assetName {
		t.Fatalf("got asset %q, want %q", gotName, assetName)
	}
	gotBytes, err := os.ReadFile(path)
	if err != nil || string(gotBytes) != string(assetContent) {
		t.Fatalf("downloaded content mismatch: %v", err)
	}

	tamperSig = true
	if _, _, err := u.DownloadAndVerify(context.Background(), "v1.2.0", tmpDir); err == nil {
		t.Fatal("expected error for invalid Ed25519 signature")
	}
	tamperSig = false

	tamperAsset = true
	if _, _, err := u.DownloadAndVerify(context.Background(), "v1.2.0", tmpDir); err == nil {
		t.Fatal("expected error for tampered asset SHA-256")
	}
}
