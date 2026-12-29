package browser

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrPrivateBusy        = errors.New("private browser profile already in use")
	ErrPrivateDisabled    = errors.New("private windows disabled by local policy")
	ErrPrivateUnsupported = errors.New("cookie restrictions cannot be verified for this private profile")
)

// LaunchPrivate requests a browser-native private window with all cookies blocked.
// This does not change any policy or an existing regular or synced profile.
func LaunchPrivate(b Browser) (*Process, error) {
	return launchPrivateIn(b, DataDir(), startBrowserProcess)
}

// LaunchPrivateSite retains native sign-in behavior. Chrome and Edge allow
// partitioned storage while blocking unpartitioned third-party cookies.
func LaunchPrivateSite(b Browser) (*Process, error) {
	return launchCookieProfile(b, DataDir(), true, startBrowserProcess)
}

func launchPrivateIn(b Browser, base string, start func(Browser, []string, string) (*Process, error)) (*Process, error) {
	return launchCookieProfile(b, base, false, start)
}

func launchCookieProfile(b Browser, base string, allowSite bool, start func(Browser, []string, string) (*Process, error)) (*Process, error) {
	if !validProfileID(b.ID) {
		return nil, os.ErrInvalid
	}
	family := b.Family
	if family == "" {
		family = b.ID
	}
	var mode string
	switch family {
	case "firefox", "firefox-esr":
		mode = "-private-window"
	case "edge":
		mode = "--inprivate"
	case "chrome":
		mode = "--incognito"
	default:
		return nil, ErrPrivateUnsupported
	}
	bucket := "block-all"
	if allowSite {
		bucket = "site-only"
	}
	dir := filepath.Join(base, "private-profiles", bucket, b.ID)
	if b.Path != "" {
		if err := checkPrivateInstall(b); err != nil {
			return nil, err
		}
	}
	if err := checkPrivate(family, dir); err != nil {
		return nil, err
	}
	if err := prepareProfile(dir, b.Firefox()); err != nil {
		return nil, err
	}
	if b.Firefox() {
		if err := seedFirefox(dir, true); err != nil {
			return nil, err
		}
		if err := prepareCookieRules(dir, true, allowSite); err != nil {
			return nil, err
		}
		return start(b, []string{"-no-remote", "-profile", dir, mode, "about:blank"}, "")
	}
	if err := prepareCookieRules(dir, false, allowSite); err != nil {
		return nil, err
	}
	if err := markFirstRunDone(dir); err != nil {
		return nil, err
	}
	return start(b, []string{"--user-data-dir=" + dir, "--profile-directory=Default", "--no-first-run", "--no-default-browser-check",
		"--disable-fre", "--disable-sync", "--new-window", mode, "about:blank"}, "")
}

// Each mode uses a separate directory so a running browser cannot silently
// route a strict request into an existing, less restrictive profile.
func prepareCookieRules(dir string, firefox, allowSite bool) error {
	var path string
	var rules []byte
	if firefox {
		path = filepath.Join(dir, "user.js")
		behavior := 2 // BEHAVIOR_REJECT
		if allowSite {
			behavior = 1 // BEHAVIOR_REJECT_FOREIGN
		}
		rules = fmt.Appendf(nil, "user_pref(\"browser.contentblocking.category\", \"custom\");\nuser_pref(\"network.cookie.cookieBehavior\", %d);\nuser_pref(\"network.cookie.cookieBehavior.pbmode\", %d);\n", behavior, behavior)
	} else {
		folder := filepath.Join(dir, "Default")
		if err := profileDirectory(folder); err != nil {
			return err
		}
		path = filepath.Join(folder, "Preferences")
		cookies := 2 // CONTENT_SETTING_BLOCK
		if allowSite {
			cookies = 1 // CONTENT_SETTING_ALLOW, third-party controls still apply
		}
		rules = fmt.Appendf(nil, "{\"profile\":{\"default_content_setting_values\":{\"cookies\":%d,\"geolocation\":2},\"cookie_controls_mode\":1,\"block_third_party_cookies\":true}}", cookies)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = f.Write(rules)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return err
	}
	if !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := validProfileFile(path); err != nil {
		return ErrPrivateUnsupported
	}
	// Browsers own their preferences. Never overwrite another setting or
	// start in a more permissive mode when the profile has been edited.
	f, err = os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	const maxPrefs = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxPrefs+1))
	if err != nil {
		return err
	}
	if len(data) > maxPrefs {
		return ErrPrivateUnsupported
	}
	if firefox {
		if !bytes.Equal(data, rules) {
			return ErrPrivateUnsupported
		}
		return nil
	}
	var prefs struct {
		Profile struct {
			Controls        int  `json:"cookie_controls_mode"`
			BlockThirdParty bool `json:"block_third_party_cookies"`
			Defaults        struct {
				Cookies     int `json:"cookies"`
				Geolocation int `json:"geolocation"`
			} `json:"default_content_setting_values"`
			Content struct {
				Exceptions struct {
					Cookies       map[string]json.RawMessage `json:"cookies"`
					Geolocation   map[string]json.RawMessage `json:"geolocation"`
					StorageAccess map[string]json.RawMessage `json:"storage_access"`
				} `json:"exceptions"`
			} `json:"content_settings"`
		} `json:"profile"`
	}
	cookies := 2
	if allowSite {
		cookies = 1
	}
	if json.Unmarshal(data, &prefs) != nil || len(prefs.Profile.Content.Exceptions.Cookies) != 0 ||
		len(prefs.Profile.Content.Exceptions.Geolocation) != 0 || len(prefs.Profile.Content.Exceptions.StorageAccess) != 0 ||
		prefs.Profile.Defaults.Cookies != cookies || prefs.Profile.Controls != 1 ||
		!prefs.Profile.BlockThirdParty || prefs.Profile.Defaults.Geolocation != 2 {
		return ErrPrivateUnsupported
	}
	return nil
}
