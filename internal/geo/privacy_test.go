package geo

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRegionPayloadLimitsAndRetention(t *testing.T) {
	old := httpClient
	t.Cleanup(func() { httpClient = old })
	const valid = `{"ip":"192.0.2.77","city":"private location","country":"private region","country_code":"NL","timezone":"Europe/Amsterdam","latitude":"51","longitude":"4"}`
	body := valid
	size := int64(-1)
	httpClient = &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() != "get.geojs.io" {
			t.Fatal("provider outside selection")
		}
		return &http.Response{StatusCode: 200, ContentLength: size, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	request := func() (Info, error) {
		return FetchAllowed(context.Background(), func(host string) bool { return host == "get.geojs.io" })
	}
	info, err := request()
	if err != nil || info.Timezone != "Europe/Amsterdam" || info.Locale != "nl-NL" || !info.HasCoordinates ||
		info.Lat != 51 || info.Lon != 4 || info.IP != "" || info.City != "" || info.Country != "" || info.CountryCode != "" {
		t.Fatal("incorrect or excessive region data")
	}
	body = valid + strings.Repeat(" ", maxGeoResponseBytes-len(valid))
	if _, err := request(); err != nil {
		t.Fatal("exact limit rejected")
	}
	for _, invalid := range []string{
		body + " ", valid + "{}", strings.Replace(valid, "private location", "\xff", 1),
		strings.Replace(valid, "Europe/Amsterdam", "private/region", 1),
	} {
		body = invalid
		if _, err := request(); err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "192.0.2.77") {
			t.Fatal("invalid provider reply accepted or leaked")
		}
	}
	body, size = valid, maxGeoResponseBytes+1
	if _, err := request(); err == nil {
		t.Fatal("advertised oversize accepted")
	}
}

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
