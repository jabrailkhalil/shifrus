package main

import (
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// The HTML and static files are public on loopback. A newly opened renderer
// exchanges one random invitation for an in-memory credential. A second
// process only needs permission to raise the window, never control the shield.
type panelAccess struct {
	mu          sync.Mutex
	api, reopen string
	invitation  string
	until       time.Time
}

func newPanelAccess(headless bool) (*panelAccess, error) {
	if headless {
		key := os.Getenv("SHIFRUS_API_TOKEN")
		_ = os.Unsetenv("SHIFRUS_API_TOKEN")
		if b, err := hex.DecodeString(key); err != nil || len(b) != 32 {
			return nil, errors.New("--no-ui requires SHIFRUS_API_TOKEN with 32 random bytes in hexadecimal")
		}
		return &panelAccess{api: key}, nil
	}
	api, err := generateSecretHex(32)
	if err != nil {
		return nil, err
	}
	reopen, err := generateSecretHex(32)
	if err != nil {
		return nil, err
	}
	return &panelAccess{api: api, reopen: reopen}, nil
}

// Only the fragment contains the invitation. It never goes to the HTTP
// server in a URL. Issuing another one invalidates a failed launch.
func (a *panelAccess) invite(base string, delayedNativeView bool) (string, error) {
	code, err := generateSecretHex(32)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.invitation = code
	a.until = time.Now().Add(60 * time.Second)
	if delayedNativeView {
		// The Mac menu item can be idle for hours before the first WebKit
		// request. This invitation stays inside the native process until then.
		a.until = time.Time{}
	}
	return base + "=" + code, nil
}

func (a *panelAccess) claim(code string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !tokenMatches(code, a.invitation) || (!a.until.IsZero() && !time.Now().Before(a.until)) {
		return false
	}
	a.invitation = ""
	return true
}

func (a *panelAccess) protect(next http.Handler, expectedHost, expectedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-DNS-Prefetch-Control", "off")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), usb=(), display-capture=(), payment=(), serial=(), accelerometer=(), gyroscope=(), browsing-topics=(), bluetooth=(), hid=(), midi=(), clipboard-read=(), publickey-credentials-get=()")
		h.Set("Cache-Control", "no-store")
		if r.Host != expectedHost || r.URL.User != nil || (r.URL.Host != "" && r.URL.Host != expectedHost) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		site := r.Header.Get("Sec-Fetch-Site")
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || (len(origins) == 1 && origins[0] != expectedOrigin) ||
			(site != "" && site != "same-origin" && site != "none") {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/api/panel-session" {
			if r.Method != http.MethodPost || len(origins) != 1 || r.URL.RawQuery != "" ||
				len(r.Header.Values("X-Panel-Invite")) != 1 || !a.claim(r.Header.Get("X-Panel-Invite")) {
				http.Error(w, "panel unavailable", http.StatusForbidden)
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"token": a.api})
			return
		}
		key := r.Header.Get("X-App-Token")
		if len(r.Header.Values("X-App-Token")) != 1 || r.URL.Query().Has("token") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !tokenMatches(key, a.api) {
			if !tokenMatches(key, a.reopen) || r.Method != http.MethodPost || r.URL.Path != "/api/open-ui" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		next.ServeHTTP(w, r)
	})
}
