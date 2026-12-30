package geo

import "testing"

func TestLocaleForCountry(t *testing.T) {
	tests := []struct {
		code       string
		wantLocale string
		wantAccept string
	}{
		{"NL", "nl-NL", "nl-NL,nl,en"},
		{"nl", "nl-NL", "nl-NL,nl,en"},
		{" us ", "en-US", "en-US,en"},
		{"DE", "de-DE", "de-DE,de,en"},
		{"CH", "de-CH", "de-CH,de,fr,en"},
		{"RU", "ru-RU", "ru-RU,ru,en"},
		{"JP", "ja-JP", "ja-JP,ja,en"},
		{"GR", "el-GR", "el-GR,el,en"},
		{"TH", "th-TH", "th-TH,th,en"},
		{"TW", "zh-TW", "zh-TW,zh,en"},
		{"ZZ", "en-US", "en-US,en"},
		{"", "en-US", "en-US,en"},
	}

	for _, tc := range tests {
		gotLocale, gotAccept := LocaleForCountry(tc.code)
		if gotLocale != tc.wantLocale || gotAccept != tc.wantAccept {
			t.Errorf("LocaleForCountry(%q) = (%q, %q), want (%q, %q)",
				tc.code, gotLocale, gotAccept, tc.wantLocale, tc.wantAccept)
		}
	}
}

func TestValidateTimezone(t *testing.T) {
	valid := []string{"UTC", "Europe/Amsterdam", "America/New_York", "Asia/Tokyo", "Etc/GMT+3"}
	for _, tz := range valid {
		if err := ValidateTimezone(tz); err != nil {
			t.Errorf("ValidateTimezone(%q) unexpected error: %v", tz, err)
		}
	}

	invalid := []string{"", "Local", "Europe//Berlin", "+03:00", "Europe/Amsterdam;rm -rf", "../etc/passwd", "/Europe/Berlin", "Mars/Olympus", "Europe/Berlin\x00"}
	for _, tz := range invalid {
		if err := ValidateTimezone(tz); err == nil {
			t.Errorf("ValidateTimezone(%q) expected error, got nil", tz)
		}
	}
}

func TestSanitizeAndValidate(t *testing.T) {
	info := Info{
		IP:             " 1.1.1.1 ",
		CountryCode:    "nl",
		Timezone:       "Europe/Amsterdam",
		Lat:            52.37,
		Lon:            4.89,
		HasCoordinates: true,
	}
	if err := sanitizeAndValidate(&info); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.IP != "1.1.1.1" || info.CountryCode != "NL" || info.Locale != "nl-NL" || !info.HasCoordinates || info.Lat != 52.37 || info.Lon != 4.89 {
		t.Fatalf("unexpected normalized info: %+v", info)
	}

	badCoords := Info{
		IP:             "8.8.8.8",
		Timezone:       "UTC",
		Lat:            200,
		Lon:            500,
		HasCoordinates: true,
	}
	if err := sanitizeAndValidate(&badCoords); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if badCoords.HasCoordinates || badCoords.Lat != 0 || badCoords.Lon != 0 {
		t.Fatalf("expected out-of-range coords reset to 0, got (%v, %v)", badCoords.Lat, badCoords.Lon)
	}

	badIP := Info{
		IP:       "not-an-ip",
		Timezone: "UTC",
	}
	if err := sanitizeAndValidate(&badIP); err == nil {
		t.Fatal("expected error for invalid IP")
	}
}
