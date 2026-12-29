package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecurityMiddleware(t *testing.T) {
	const (
		host   = "127.0.0.1:45678"
		origin = "http://127.0.0.1:45678"
		token  = "0123456789abcdef0123456789abcdef"
	)

	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := (&panelAccess{api: token}).protect(inner, host, origin)

	t.Run("rejects mismatched host (DNS rebinding)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, origin+"/api/state", nil)
		req.Host = "evil.example:45678"
		req.Header.Set("X-App-Token", token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("got status %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("rejects missing token on api", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, origin+"/api/state", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
		}
	})

	t.Run("rejects foreign origin on api", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, origin+"/api/stop", nil)
		req.Host = host
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("X-App-Token", token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("got status %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("allows valid api request with header token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, origin+"/api/stop", nil)
		req.Host = host
		req.Header.Set("Origin", origin)
		req.Header.Set("X-App-Token", token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("got status %d, want %d", rec.Code, http.StatusOK)
		}
		if rec.Header().Get("Content-Security-Policy") == "" {
			t.Fatal("missing CSP header")
		}
	})

	t.Run("query credentials are not accepted even for events", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, origin+"/api/events?token="+token, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("query token authenticated the event stream: %d", rec.Code)
		}

		req2 := httptest.NewRequest(http.MethodGet, origin+"/api/state?token="+token, nil)
		req2.Host = host
		rec2 := httptest.NewRecorder()
		handler.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("query token must not authenticate /api/state: got %d", rec2.Code)
		}
	})
}

func withSecurityMiddleware(next http.Handler, host, origin, token string) http.Handler {
	return (&panelAccess{api: token}).protect(next, host, origin)
}
