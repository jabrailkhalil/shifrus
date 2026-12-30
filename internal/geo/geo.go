package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"
)

const maxGeoResponseBytes = 32 << 10 // Same decoded payload cap as the extension.

var httpClient = &http.Client{
	Timeout: 5 * time.Second,
	// A geolocation service must not redirect a user's request to a third party.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
	},
}

type Info struct {
	IP             string    `json:"-"`
	Country        string    `json:"country"`
	CountryCode    string    `json:"countryCode"`
	City           string    `json:"-"`
	Timezone       string    `json:"timezone"`
	Lat            float64   `json:"-"`
	Lon            float64   `json:"-"`
	HasCoordinates bool      `json:"hasCoordinates"`
	Locale         string    `json:"locale"`
	AcceptLanguage string    `json:"acceptLanguage"`
	Provider       string    `json:"provider"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type localePair struct {
	locale         string
	acceptLanguage string
}

var countryLocales = map[string]localePair{
	"US": {locale: "en-US", acceptLanguage: "en-US,en"},
	"GB": {locale: "en-GB", acceptLanguage: "en-GB,en"},
	"CA": {locale: "en-CA", acceptLanguage: "en-CA,en"},
	"AU": {locale: "en-AU", acceptLanguage: "en-AU,en"},
	"NZ": {locale: "en-NZ", acceptLanguage: "en-NZ,en"},
	"IE": {locale: "en-IE", acceptLanguage: "en-IE,en"},
	"ZA": {locale: "en-ZA", acceptLanguage: "en-ZA,en"},
	"SG": {locale: "en-SG", acceptLanguage: "en-SG,en"},
	"IN": {locale: "en-IN", acceptLanguage: "en-IN,en"},
	"PH": {locale: "en-PH", acceptLanguage: "en-PH,en"},
	"NG": {locale: "en-NG", acceptLanguage: "en-NG,en"},
	"KE": {locale: "en-KE", acceptLanguage: "en-KE,en"},
	"NL": {locale: "nl-NL", acceptLanguage: "nl-NL,nl,en"},
	"DE": {locale: "de-DE", acceptLanguage: "de-DE,de,en"},
	"AT": {locale: "de-AT", acceptLanguage: "de-AT,de,en"},
	"CH": {locale: "de-CH", acceptLanguage: "de-CH,de,fr,en"},
	"LU": {locale: "fr-LU", acceptLanguage: "fr-LU,fr,de,en"},
	"FR": {locale: "fr-FR", acceptLanguage: "fr-FR,fr,en"},
	"BE": {locale: "nl-BE", acceptLanguage: "nl-BE,nl,fr,en"},
	"ES": {locale: "es-ES", acceptLanguage: "es-ES,es,en"},
	"IT": {locale: "it-IT", acceptLanguage: "it-IT,it,en"},
	"PT": {locale: "pt-PT", acceptLanguage: "pt-PT,pt,en"},
	"PL": {locale: "pl-PL", acceptLanguage: "pl-PL,pl,en"},
	"SE": {locale: "sv-SE", acceptLanguage: "sv-SE,sv,en"},
	"NO": {locale: "nb-NO", acceptLanguage: "nb-NO,nb,en"},
	"FI": {locale: "fi-FI", acceptLanguage: "fi-FI,fi,en"},
	"DK": {locale: "da-DK", acceptLanguage: "da-DK,da,en"},
	"IS": {locale: "is-IS", acceptLanguage: "is-IS,is,en"},
	"CZ": {locale: "cs-CZ", acceptLanguage: "cs-CZ,cs,en"},
	"SK": {locale: "sk-SK", acceptLanguage: "sk-SK,sk,en"},
	"HU": {locale: "hu-HU", acceptLanguage: "hu-HU,hu,en"},
	"GR": {locale: "el-GR", acceptLanguage: "el-GR,el,en"},
	"CY": {locale: "el-CY", acceptLanguage: "el-CY,el,en"},
	"MT": {locale: "en-MT", acceptLanguage: "en-MT,en"},
	"HR": {locale: "hr-HR", acceptLanguage: "hr-HR,hr,en"},
	"SI": {locale: "sl-SI", acceptLanguage: "sl-SI,sl,en"},
	"RS": {locale: "sr-RS", acceptLanguage: "sr-RS,sr,en"},
	"BA": {locale: "bs-BA", acceptLanguage: "bs-BA,bs,en"},
	"ME": {locale: "sr-ME", acceptLanguage: "sr-ME,sr,en"},
	"MK": {locale: "mk-MK", acceptLanguage: "mk-MK,mk,en"},
	"AL": {locale: "sq-AL", acceptLanguage: "sq-AL,sq,en"},
	"TR": {locale: "tr-TR", acceptLanguage: "tr-TR,tr,en"},
	"JP": {locale: "ja-JP", acceptLanguage: "ja-JP,ja,en"},
	"KR": {locale: "ko-KR", acceptLanguage: "ko-KR,ko,en"},
	"HK": {locale: "zh-HK", acceptLanguage: "zh-HK,zh,en"},
	"TW": {locale: "zh-TW", acceptLanguage: "zh-TW,zh,en"},
	"CN": {locale: "zh-CN", acceptLanguage: "zh-CN,zh,en"},
	"TH": {locale: "th-TH", acceptLanguage: "th-TH,th,en"},
	"VN": {locale: "vi-VN", acceptLanguage: "vi-VN,vi,en"},
	"ID": {locale: "id-ID", acceptLanguage: "id-ID,id,en"},
	"MY": {locale: "ms-MY", acceptLanguage: "ms-MY,ms,en"},
	"BR": {locale: "pt-BR", acceptLanguage: "pt-BR,pt,en"},
	"MX": {locale: "es-MX", acceptLanguage: "es-MX,es,en"},
	"AR": {locale: "es-AR", acceptLanguage: "es-AR,es,en"},
	"CL": {locale: "es-CL", acceptLanguage: "es-CL,es,en"},
	"CO": {locale: "es-CO", acceptLanguage: "es-CO,es,en"},
	"PE": {locale: "es-PE", acceptLanguage: "es-PE,es,en"},
	"UY": {locale: "es-UY", acceptLanguage: "es-UY,es,en"},
	"EC": {locale: "es-EC", acceptLanguage: "es-EC,es,en"},
	"CR": {locale: "es-CR", acceptLanguage: "es-CR,es,en"},
	"PA": {locale: "es-PA", acceptLanguage: "es-PA,es,en"},
	"IL": {locale: "he-IL", acceptLanguage: "he-IL,he,en"},
	"AE": {locale: "ar-AE", acceptLanguage: "ar-AE,ar,en"},
	"SA": {locale: "ar-SA", acceptLanguage: "ar-SA,ar,en"},
	"EG": {locale: "ar-EG", acceptLanguage: "ar-EG,ar,en"},
	"KZ": {locale: "ru-KZ", acceptLanguage: "ru-KZ,ru,kk,en"},
	"UA": {locale: "uk-UA", acceptLanguage: "uk-UA,uk,en"},
	"RU": {locale: "ru-RU", acceptLanguage: "ru-RU,ru,en"},
	"BY": {locale: "ru-BY", acceptLanguage: "ru-BY,ru,be,en"},
	"MD": {locale: "ro-MD", acceptLanguage: "ro-MD,ro,ru,en"},
	"GE": {locale: "ka-GE", acceptLanguage: "ka-GE,ka,en"},
	"AM": {locale: "hy-AM", acceptLanguage: "hy-AM,hy,en"},
	"AZ": {locale: "az-AZ", acceptLanguage: "az-AZ,az,en"},
	"UZ": {locale: "uz-UZ", acceptLanguage: "uz-UZ,uz,ru,en"},
	"RO": {locale: "ro-RO", acceptLanguage: "ro-RO,ro,en"},
	"BG": {locale: "bg-BG", acceptLanguage: "bg-BG,bg,en"},
	"LV": {locale: "lv-LV", acceptLanguage: "lv-LV,lv,en"},
	"LT": {locale: "lt-LT", acceptLanguage: "lt-LT,lt,en"},
	"EE": {locale: "et-EE", acceptLanguage: "et-EE,et,en"},
}

func LocaleForCountry(code string) (string, string) {
	if pair, ok := countryLocales[strings.ToUpper(strings.TrimSpace(code))]; ok {
		return pair.locale, pair.acceptLanguage
	}
	return "en-US", "en-US,en"
}

func ValidateTimezone(tz string) error {
	tz = strings.TrimSpace(tz)
	if tz == "" || len(tz) > 64 {
		return errors.New("invalid timezone length")
	}
	// Go accepts "Local" as the device zone. A network response must never select it.
	if (tz != "UTC" && !strings.Contains(tz, "/")) || strings.Contains(tz, "//") ||
		strings.HasPrefix(tz, "/") || strings.HasSuffix(tz, "/") || strings.Contains(tz, "..") {
		return errors.New("invalid timezone path")
	}
	for i := 0; i < len(tz); i++ {
		c := tz[i]
		valid := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '/' || c == '_' || c == '-' || c == '+'
		if !valid {
			return errors.New("invalid timezone character")
		}
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("unknown timezone %q: %w", tz, err)
	}
	return nil
}

func sanitizeAndValidate(info *Info) error {
	info.IP = strings.TrimSpace(info.IP)
	if net.ParseIP(info.IP) == nil {
		return errors.New("invalid IP address")
	}
	info.Timezone = strings.TrimSpace(info.Timezone)
	if err := ValidateTimezone(info.Timezone); err != nil {
		return err
	}
	info.Country = strings.TrimSpace(info.Country)
	info.City = strings.TrimSpace(info.City)
	info.CountryCode = strings.ToUpper(strings.TrimSpace(info.CountryCode))

	if !info.HasCoordinates || math.IsNaN(info.Lat) || math.IsInf(info.Lat, 0) ||
		math.IsNaN(info.Lon) || math.IsInf(info.Lon, 0) ||
		info.Lat < -90 || info.Lat > 90 ||
		info.Lon < -180 || info.Lon > 180 {
		info.HasCoordinates = false
		info.Lat = 0
		info.Lon = 0
	}

	info.Locale, info.AcceptLanguage = LocaleForCountry(info.CountryCode)
	info.UpdatedAt = time.Now().UTC()
	return nil
}

func Providers() []string {
	return []string{"get.geojs.io", "ipwho.is", "ipinfo.io", "ipapi.co"}
}

func Fetch(ctx context.Context) (Info, error) {
	return FetchAllowed(ctx, nil)
}

// Check each fallback too. A failed VPN-routed provider must not cause
// a request to one routed directly (or vice versa).
func FetchAllowed(ctx context.Context, allow func(string) bool) (Info, error) {
	providers := []func(context.Context) (Info, error){
		fetchGeoJS,
		fetchIPWhoIs,
		fetchIPInfo,
		fetchIPAPICo,
	}

	var errs []string
	names := Providers()
	for i, fn := range providers {
		if allow != nil && !allow(names[i]) {
			continue
		}
		if ctx.Err() != nil {
			return Info{}, ctx.Err()
		}
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		info, err := fn(pctx)
		cancel()
		if err != nil {
			errs = append(errs, names[i]+": unavailable")
			continue
		}
		if err := sanitizeAndValidate(&info); err != nil {
			errs = append(errs, names[i]+": invalid region")
			continue
		}
		// The provider can return an IP for validation. No caller needs
		// that identifier, arbitrary place labels or a raw country string.
		info.IP, info.City, info.Country, info.CountryCode = "", "", "", ""
		return info, nil
	}
	if len(errs) == 0 {
		return Info{}, errors.New("no geolocation providers returned a valid timezone")
	}
	return Info{}, fmt.Errorf("all geolocation providers failed: %s", strings.Join(errs, "; "))
}

func doJSON(ctx context.Context, rawURL string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	// The provider only needs the source IP. Do not send a device or build identifier.
	req.Header.Set("User-Agent", "")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.ContentLength > maxGeoResponseBytes {
		return errors.New("region response too large")
	}
	// A decoder over a limited reader could accept a valid prefix while
	// ignoring excess bytes, a second document or invalid UTF-8.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGeoResponseBytes+1))
	if err != nil || len(raw) > maxGeoResponseBytes || !utf8.Valid(raw) || json.Unmarshal(raw, dst) != nil {
		return errors.New("invalid region response")
	}
	return nil
}

// Missing coordinates must never be treated as a real point on the equator.
// Zero is valid for either axis, so retain presence separately from the value.
func numericCoords(lat, lon *float64) (float64, float64, bool) {
	if lat == nil || lon == nil {
		return 0, 0, false
	}
	return *lat, *lon, true
}

func parseCoords(latStr, lonStr string) (float64, float64, bool) {
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(latStr), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(lonStr), 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lat, lon, true
}

func fetchGeoJS(ctx context.Context) (Info, error) {
	var r struct {
		IP          string `json:"ip"`
		CountryCode string `json:"country_code"`
		Latitude    string `json:"latitude"`
		Longitude   string `json:"longitude"`
		Timezone    string `json:"timezone"`
	}
	if err := doJSON(ctx, "https://get.geojs.io/v1/ip/geo.json", &r); err != nil {
		return Info{}, fmt.Errorf("geojs.io: %w", err)
	}
	if r.Timezone == "" {
		return Info{}, errors.New("geojs.io: empty timezone")
	}
	lat, lon, present := parseCoords(r.Latitude, r.Longitude)
	return Info{
		IP:             r.IP,
		CountryCode:    r.CountryCode,
		Timezone:       r.Timezone,
		Lat:            lat,
		Lon:            lon,
		HasCoordinates: present,
		Provider:       "geojs.io",
	}, nil
}

func fetchIPWhoIs(ctx context.Context) (Info, error) {
	var r struct {
		Success     bool     `json:"success"`
		IP          string   `json:"ip"`
		CountryCode string   `json:"country_code"`
		Latitude    *float64 `json:"latitude"`
		Longitude   *float64 `json:"longitude"`
		Timezone    struct {
			ID string `json:"id"`
		} `json:"timezone"`
	}
	if err := doJSON(ctx, "https://ipwho.is/", &r); err != nil {
		return Info{}, fmt.Errorf("ipwho.is: %w", err)
	}
	if !r.Success {
		return Info{}, errors.New("ipwho.is: location unavailable")
	}
	if r.Timezone.ID == "" {
		return Info{}, errors.New("ipwho.is: empty timezone")
	}
	lat, lon, present := numericCoords(r.Latitude, r.Longitude)
	return Info{
		IP:             r.IP,
		CountryCode:    r.CountryCode,
		Timezone:       r.Timezone.ID,
		Lat:            lat,
		Lon:            lon,
		HasCoordinates: present,
		Provider:       "ipwho.is",
	}, nil
}

func fetchIPInfo(ctx context.Context) (Info, error) {
	var r struct {
		IP       string `json:"ip"`
		Country  string `json:"country"`
		Loc      string `json:"loc"`
		Timezone string `json:"timezone"`
	}
	if err := doJSON(ctx, "https://ipinfo.io/json", &r); err != nil {
		return Info{}, fmt.Errorf("ipinfo.io: %w", err)
	}
	if r.Timezone == "" {
		return Info{}, errors.New("ipinfo.io: empty timezone")
	}
	var lat, lon float64
	var present bool
	if parts := strings.Split(r.Loc, ","); len(parts) == 2 {
		lat, lon, present = parseCoords(parts[0], parts[1])
	}
	return Info{
		IP:             r.IP,
		CountryCode:    r.Country,
		Timezone:       r.Timezone,
		Lat:            lat,
		Lon:            lon,
		HasCoordinates: present,
		Provider:       "ipinfo.io",
	}, nil
}

func fetchIPAPICo(ctx context.Context) (Info, error) {
	var r struct {
		IP          string   `json:"ip"`
		CountryCode string   `json:"country_code"`
		Latitude    *float64 `json:"latitude"`
		Longitude   *float64 `json:"longitude"`
		Timezone    string   `json:"timezone"`
		Error       bool     `json:"error"`
	}
	if err := doJSON(ctx, "https://ipapi.co/json/", &r); err != nil {
		return Info{}, fmt.Errorf("ipapi.co: %w", err)
	}
	if r.Error {
		return Info{}, errors.New("ipapi.co: location unavailable")
	}
	if r.Timezone == "" {
		return Info{}, errors.New("ipapi.co: empty timezone")
	}
	lat, lon, present := numericCoords(r.Latitude, r.Longitude)
	return Info{
		IP:             r.IP,
		CountryCode:    r.CountryCode,
		Timezone:       r.Timezone,
		Lat:            lat,
		Lon:            lon,
		HasCoordinates: present,
		Provider:       "ipapi.co",
	}, nil
}
