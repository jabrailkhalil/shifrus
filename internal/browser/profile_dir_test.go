package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func neverLaunch(*testing.T) func(Browser, []string, string) (*Process, error) {
	return func(Browser, []string, string) (*Process, error) { panic("unexpected browser launch") }
}

func TestInvalidProfileIDsAreRejectedBeforeOpeningAnyBrowser(t *testing.T) {
	base := t.TempDir()
	for _, id := range []string{"", ".", "..", "../firefox", "/chrome", "chrome:fork", "a\\b", "chrome ", "chro\nme", "firefox\x00another", strings.Repeat("x", 130)} {
		b := Browser{ID: id, Family: "chrome"}
		if _, err := launchLocalIn(b, base, neverLaunch(t)); err == nil {
			t.Fatal(id)
		}
		if _, err := launchPrivateIn(b, base, neverLaunch(t)); err == nil {
			t.Fatal(id)
		}
		if _, err := launchWebIn(b, base, neverLaunch(t)); err == nil {
			t.Fatal(id)
		}
		if validProfileID(id) {
			t.Fatal("unsafe profile ID", id)
		}
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatal("unexpected writes", entries, err)
	}
}

func TestProfileLinkCannotPointToOrdinaryBrowserData(t *testing.T) {
	for _, name := range []string{"local", "private", "site", "web", "default", "first run", "cookie file", "user.js"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			personal := filepath.Join(base, "ordinary user profile")
			if err := os.Mkdir(personal, 0700); err != nil {
				t.Fatal(err)
			}
			original := filepath.Join(personal, "Preferences")
			if err := os.WriteFile(original, []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
			b := Browser{ID: "chrome"}
			launch := launchLocalIn
			path := filepath.Join(base, "local-profiles")
			target := personal
			private := filepath.Join(base, "private-profiles", "block-all", "chrome")
			switch name {
			case "private":
				path = private
				launch = launchPrivateIn
			case "site":
				path = filepath.Join(base, "private-profiles", "site-only", "chrome")
			case "web":
				path = filepath.Join(base, "web-profiles", "claude")
				launch = launchWebIn
			case "default":
				path = filepath.Join(private, "Default")
				launch = launchPrivateIn
			case "first run":
				path = filepath.Join(path, "chrome", "First Run")
				target = original
			case "cookie file":
				path = filepath.Join(private, "Default", "Preferences")
				target = original
				launch = launchPrivateIn
			case "user.js":
				path = filepath.Join(base, "private-profiles", "block-all", "firefox", "user.js")
				target = original
				b.ID = "firefox"
				launch = launchPrivateIn
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Skip("links unavailable", err)
			}
			var err error
			if name == "site" {
				_, err = launchCookieProfile(b, base, true, neverLaunch(t))
			} else {
				_, err = launch(b, base, neverLaunch(t))
			}
			if err == nil {
				t.Fatal("link accepted")
			}
			data, err := os.ReadFile(original)
			if err != nil || string(data) != "existing" {
				t.Fatal("overwritten settings", err)
			}
			if entries, err := os.ReadDir(personal); err != nil || len(entries) != 1 {
				t.Fatal("wrote to existing browser profile", entries, err)
			}
		})
	}
}

func TestPrivatePolicyRejectsExternalOverridesWithoutWriting(t *testing.T) {
	for _, change := range []struct{ key, replace string }{
		{`"block_third_party_cookies":true`, `"block_third_party_cookies":false`},
		{`"geolocation":2`, `"geolocation":1`},
		{`"cookie_controls_mode":1`, `"cookie_controls_mode":0`},
		{`"profile":{`, `"profile":{"content_settings":{"exceptions":{"cookies":{"*":{}}}},`},
		{`"profile":{`, `"profile":{"content_settings":{"exceptions":{"geolocation":{"*":{}}}},`},
		{`"profile":{`, `"profile":{"content_settings":{"exceptions":{"storage_access":{"*":{}}}},`},
	} {
		dir := t.TempDir()
		if err := prepareCookieRules(dir, false, false); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "Default", "Preferences")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(string(data), change.key, change.replace, 1)
		if err := os.WriteFile(file, []byte(edited), 0600); err != nil {
			t.Fatal(err)
		}
		if err := prepareCookieRules(dir, false, false); err != ErrPrivateUnsupported {
			t.Fatal("relaxed policy accepted", err)
		}
		data, err = os.ReadFile(file)
		if err != nil || string(data) != edited {
			t.Fatal("existing preference overwritten", err)
		}
	}
}
