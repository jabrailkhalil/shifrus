package updater

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultRepo   = "jabrailkhalil/shifrus"
	CheckInterval = 2 * time.Hour

	maxChecksumsBytes = 1 << 20   // 1 MB
	maxSignatureBytes = 4096      // 4 KB
	maxAssetBytes     = 200 << 20 // 200 MB
)

type Updater struct {
	BaseURL   string
	PublicKey ed25519.PublicKey
	Client    *http.Client
}

// Only enable self-installation on the platform that has a Shifrus release.
func Default() (*Updater, error) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return nil, nil
	}
	key, err := PublicKey()
	if err != nil {
		return nil, err
	}
	return &Updater{PublicKey: key}, nil
}

func (u *Updater) baseURL() string {
	b := strings.TrimRight(u.BaseURL, "/")
	if b == "" {
		return "https://github.com/" + DefaultRepo
	}
	return b
}

func (u *Updater) httpClient() *http.Client {
	client := http.Client{Timeout: 30 * time.Second}
	if u.Client != nil {
		client = *u.Client
	}
	// Release checks and downloads are public. Keep them independent of
	// any cookie jar or identity attached to an injected HTTP client.
	client.Jar = nil
	prior := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if prior != nil {
			if err := prior(req, via); err != nil {
				return err
			}
		}
		// GitHub sends a signed asset URL. Permit that single HTTPS hop
		// without forwarding the release URL or following further redirects.
		if len(via) != 1 || via[0].URL.Scheme != "https" || via[0].URL.Host != "github.com" ||
			!strings.HasPrefix(via[0].URL.Path, "/"+DefaultRepo+"/releases/download/") ||
			req.URL.Scheme != "https" || req.URL.User != nil || req.Method != http.MethodGet {
			return http.ErrUseLastResponse
		}
		switch req.URL.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		default:
			return http.ErrUseLastResponse
		}
		req.Header.Del("Referer")
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		req.Header.Set("User-Agent", "")
		return nil
	}
	return &client
}

func (u *Updater) noRedirectClient() *http.Client {
	base := u.httpClient()
	cp := *base
	cp.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &cp
}

func (u *Updater) downloadClient() *http.Client {
	base := u.httpClient()
	cp := *base
	if cp.Timeout < 5*time.Minute {
		cp.Timeout = 5 * time.Minute
	}
	return &cp
}

// CheckLatest checks GitHub releases/latest redirect without hitting the
// rate-limited GitHub REST API (important for shared VPN exit IPs).
func (u *Updater) CheckLatest(ctx context.Context, currentVersion string) (string, bool, error) {
	if _, _, _, ok := ParseSemver(currentVersion); !ok {
		return "", false, nil
	}

	latestURL := u.baseURL() + "/releases/latest"
	client := u.noRedirectClient()

	resp, err := doRequest(ctx, client, http.MethodHead, latestURL)
	if err != nil {
		return "", false, err
	}
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusMethodNotAllowed {
		resp, err = doRequest(ctx, client, http.MethodGet, latestURL)
		if err != nil {
			return "", false, err
		}
		_ = resp.Body.Close()
	}

	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", false, fmt.Errorf("unexpected release check status %d", resp.StatusCode)
	}

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	tag := extractTagFromLocation(loc)
	if tag == "" {
		return "", false, fmt.Errorf("could not parse latest release tag")
	}
	if IsNewer(tag, currentVersion) {
		return tag, true, nil
	}
	return tag, false, nil
}

func doRequest(ctx context.Context, client *http.Client, method, targetURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "")
	resp, err := client.Do(req)
	if err != nil {
		// Redirect targets may contain temporary asset credentials. Never
		// include a signed URL or proxy details in the panel's error state.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("release request failed")
	}
	return resp, nil
}

func extractTagFromLocation(loc string) string {
	if loc == "" {
		return ""
	}
	parsed, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	const marker = "/releases/tag/"
	idx := strings.Index(parsed.Path, marker)
	if idx < 0 {
		return ""
	}
	raw := strings.Trim(parsed.Path[idx+len(marker):], "/")
	if slash := strings.IndexByte(raw, '/'); slash >= 0 {
		raw = raw[:slash]
	}
	return NormalizeTag(raw)
}

func AssetName(goos, goarch string) (string, error) {
	switch goos {
	case "darwin":
		return "Shifrus-macos-universal.zip", nil
	case "windows":
		if goarch == "amd64" {
			return "shifrus-windows-amd64.exe", nil
		}
	case "linux":
		if goarch == "amd64" || goarch == "arm64" {
			return fmt.Sprintf("shifrus-linux-%s.tar.gz", goarch), nil
		}
	}
	return "", fmt.Errorf("автообновление не поддерживается для %s/%s", goos, goarch)
}

func ParseChecksum(checksums []byte, assetName string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(checksums))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hashHex := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		if name != assetName {
			continue
		}
		if len(hashHex) != 64 {
			return "", errors.New("некорректная длина SHA-256 в checksums.txt")
		}
		if _, err := hex.DecodeString(hashHex); err != nil {
			return "", errors.New("некорректный SHA-256 в checksums.txt")
		}
		return hashHex, nil
	}
	return "", fmt.Errorf("в checksums.txt не найдена сумма для %s", assetName)
}

func (u *Updater) fetchBytes(ctx context.Context, targetURL string, maxBytes int64) ([]byte, error) {
	resp, err := doRequest(ctx, u.httpClient(), http.MethodGet, targetURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d при загрузке %s", resp.StatusCode, filepath.Base(targetURL))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("файл %s превышает допустимый размер", filepath.Base(targetURL))
	}
	return data, nil
}

func (u *Updater) DownloadAndVerify(ctx context.Context, tag, destDir string) (string, string, error) {
	normTag := NormalizeTag(tag)
	if normTag == "" {
		return "", "", errors.New("некорректный тег версии")
	}

	assetName, err := AssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", "", err
	}

	releaseBase := fmt.Sprintf("%s/releases/download/%s", u.baseURL(), normTag)

	checksumsBytes, err := u.fetchBytes(ctx, releaseBase+"/checksums.txt", maxChecksumsBytes)
	if err != nil {
		return "", "", fmt.Errorf("загрузка checksums.txt: %w", err)
	}

	sigBytes, err := u.fetchBytes(ctx, releaseBase+"/checksums.txt.sig", maxSignatureBytes)
	if err != nil {
		return "", "", fmt.Errorf("загрузка подписи обновления: %w", err)
	}

	if err := VerifySignature(u.PublicKey, checksumsBytes, sigBytes); err != nil {
		return "", "", err
	}

	// Bind the signed checksums to the requested tag. A valid older
	// signature must not be usable to serve an older executable here.
	if !bytes.HasPrefix(checksumsBytes, []byte("# Shifrus "+normTag+"\n")) {
		return "", "", errors.New("подпись относится к другой версии")
	}
	expectedHex, err := ParseChecksum(checksumsBytes, assetName)
	if err != nil {
		return "", "", err
	}

	assetURL := releaseBase + "/" + assetName
	resp, err := doRequest(ctx, u.downloadClient(), http.MethodGet, assetURL)
	if err != nil {
		return "", "", fmt.Errorf("загрузка %s: %w", assetName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("HTTP %d при загрузке %s", resp.StatusCode, assetName)
	}

	destPath := filepath.Join(destDir, assetName)
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", "", err
	}

	h := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxAssetBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(destPath)
		return "", "", fmt.Errorf("загрузка %s: %w", assetName, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return "", "", closeErr
	}
	if written > maxAssetBytes {
		_ = os.Remove(destPath)
		return "", "", errors.New("файл обновления превышает допустимый размер")
	}

	actualHex := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(actualHex), []byte(expectedHex)) != 1 {
		_ = os.Remove(destPath)
		return "", "", errors.New("не совпала контрольная сумма SHA-256")
	}

	return destPath, assetName, nil
}

// Apply downloads, verifies (Ed25519 + SHA-256), stages, and atomically installs
// the update for tag. beforeReplace is invoked only after verification and staging
// succeed, right before swapping the binary and relaunching.
func (u *Updater) Apply(ctx context.Context, tag string, beforeReplace func()) error {
	tmpDir, err := os.MkdirTemp("", "shifrus-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	assetPath, _, err := u.DownloadAndVerify(ctx, tag, tmpDir)
	if err != nil {
		return err
	}

	return installVerifiedAsset(assetPath, beforeReplace)
}
