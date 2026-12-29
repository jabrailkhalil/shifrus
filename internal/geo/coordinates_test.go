package geo

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type locationResponse string

func (body locationResponse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

func TestIncompleteCoordinatesFromProviders(t *testing.T) {
	original := httpClient
	t.Cleanup(func() { httpClient = original })
	tests := []struct {
		name    string
		fetch   func(context.Context) (Info, error)
		body    string
		present bool
	}{
		{"GeoJS missing field", fetchGeoJS, `{"timezone":"UTC","latitude":"51"}`, false},
		{"ipwho.is missing field", fetchIPWhoIs, `{"success":true,"timezone":{"id":"UTC"},"longitude":9}`, false},
		{"ipinfo.io malformed pair", fetchIPInfo, `{"timezone":"UTC","loc":"12,missing"}`, false},
		{"ipapi.co null axis", fetchIPAPICo, `{"timezone":"UTC","latitude":null,"longitude":35}`, false},
		{"ipapi.co complete zero", fetchIPAPICo, `{"timezone":"UTC","latitude":0,"longitude":0}`, true},
		{"GeoJS complete zero", fetchGeoJS, `{"timezone":"UTC","latitude":"0","longitude":"0"}`, true},
		{"ipwho.is equator", fetchIPWhoIs, `{"success":true,"timezone":{"id":"UTC"},"latitude":0,"longitude":2}`, true},
		{"ipinfo.io invalid coordinates", fetchIPInfo, `{"timezone":"UTC","loc":"90,200"}`, false},
		{"GeoJS non-finite", fetchGeoJS, `{"timezone":"UTC","latitude":"NaN","longitude":"2"}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			httpClient = &http.Client{Transport: locationResponse(tc.body)}
			got, err := tc.fetch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			got.IP = "192.0.2.1"
			if err := sanitizeAndValidate(&got); err != nil {
				t.Fatal(err)
			}
			if got.HasCoordinates != tc.present || (!tc.present && (got.Lat != 0 || got.Lon != 0)) {
				t.Fatalf("unexpected coordinates %+v", got)
			}
		})
	}
}
