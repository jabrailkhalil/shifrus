package geo

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFallbackKeepsPolicy(t *testing.T) {
	old := httpClient
	defer func() { httpClient = old }()
	var called []string
	httpClient = &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		called = append(called, r.URL.Hostname())
		return nil, errors.New("mock offline")
	})}
	for i, host := range Providers() {
		called = nil
		_, err := FetchAllowed(context.Background(), func(s string) bool { return s == host })
		if err == nil || len(called) != 1 || called[0] != host {
			t.Fatal("wrong fallback", i, called)
		}
	}
	called = nil
	_, err := FetchAllowed(context.Background(), func(string) bool { return false })
	if err == nil || len(called) > 0 {
		t.Fatal("network on mismatch")
	}
}
