package updater

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
)

// All tests use an in-memory RoundTripper, including the GitHub CDN hop.
type releaseTransport func(*http.Request) (*http.Response, error)

func (rt releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }

const releaseFile = "https://github.com/" + DefaultRepo + "/releases/download/v1.2.3/checksums.txt"

func TestPublicDownloadRedirectPrivacy(t *testing.T) {
	for _, tc := range []struct {
		target string
		allow  bool
	}{
		{"https://release-assets.githubusercontent.com/asset?sig=temporary", true},
		{"https://objects.githubusercontent.com/asset", true},
		{"http://release-assets.githubusercontent.com/asset", false},
		{"https://other.invalid/file", false},
		{"https://release-assets.githubusercontent.com.example.invalid/file", false},
		{"https://release-assets.githubusercontent.com:8443/file", false},
		{"https://account@objects.githubusercontent.com/file", false},
		{"https://github.com/other/project", false},
	} {
		t.Run(tc.target, func(t *testing.T) {
			jar, _ := cookiejar.New(nil)
			for _, raw := range []string{releaseFile, tc.target} {
				address, _ := url.Parse(raw)
				jar.SetCookies(address, []*http.Cookie{{Name: "session", Value: "private", Path: "/"}})
			}
			calls := 0
			client := &http.Client{Jar: jar, Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				for _, key := range []string{"Cookie", "Referer", "Authorization", "User-Agent"} {
					if r.Header.Get(key) != "" {
						t.Fatalf("sent %s", key)
					}
				}
				if calls == 1 {
					if r.URL.String() != releaseFile {
						t.Fatal("unexpected initial request")
					}
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {tc.target}}, Body: http.NoBody}, nil
				}
				if !tc.allow || calls != 2 || r.URL.String() != tc.target {
					t.Fatal("unexpected redirect")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
			})}
			u := &Updater{Client: client}
			data, err := u.fetchBytes(t.Context(), releaseFile, 32)
			if tc.allow && (err != nil || string(data) != "ok" || calls != 2) || !tc.allow && (err == nil || calls != 1) {
				t.Fatalf("calls=%d result=%q err=%v", calls, data, err)
			}
			if client.Jar != jar || client.CheckRedirect != nil {
				t.Fatal("modified shared client")
			}
		})
	}
}

func TestDownloadDoesNotForwardSignedLink(t *testing.T) {
	const signed = "https://release-assets.githubusercontent.com/asset?sig=temporary-secret"
	for _, transportError := range []bool{false, true} {
		calls := 0
		u := &Updater{Client: &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > 2 {
				t.Fatal("signed asset redirected again")
			}
			if calls == 2 && transportError {
				return nil, errors.New("connection failed for " + signed)
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {signed}}, Body: http.NoBody}, nil
		})}}
		_, err := u.fetchBytes(t.Context(), releaseFile, 32)
		if calls != 2 || err == nil || strings.Contains(err.Error(), "temporary-secret") {
			t.Fatalf("calls=%d error=%v", calls, err)
		}
	}
}

func TestUpdateCheckDoesNotDownloadOrSendVersion(t *testing.T) {
	calls := 0
	u := &Updater{Client: &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "HEAD" || r.URL.String() != "https://github.com/"+DefaultRepo+"/releases/latest" || r.Header.Get("User-Agent") != "" {
			t.Fatal("unnecessary request details")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://github.com/" + DefaultRepo + "/releases/tag/v2.0.0"}}, Body: http.NoBody}, nil
	})}}
	tag, newer, err := u.CheckLatest(context.Background(), "1.2.3")
	if err != nil || !newer || tag != "v2.0.0" || calls != 1 {
		t.Fatalf("calls=%d tag=%s err=%v", calls, tag, err)
	}
}
