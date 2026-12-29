package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestProviderCannotRedirectOrReceiveDeviceHeaders(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Method != "GET" || r.ContentLength != 0 || r.URL.RawQuery != "" {
			t.Error("unexpected payload")
		}
		for _, field := range []string{"Authorization", "Cookie", "Referer", "User-Agent", "X-Forwarded-For"} {
			if r.Header.Get(field) != "" {
				t.Error("unexpected " + field)
			}
		}
		if r.URL.Path == "/private" {
			w.Write([]byte("{}"))
			return
		}
		http.Redirect(w, r, "/private", http.StatusFound)
	}))
	defer server.Close()
	if doJSON(context.Background(), server.URL, new(any)) == nil || count.Load() != 1 {
		t.Error("redirect followed")
	}
}
