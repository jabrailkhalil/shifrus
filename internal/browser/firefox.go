package browser

import (
	"errors"
	"os"
	"path/filepath"
)

// Seed a new app-owned profile only. prefs.js is owned by Firefox from
// this point on. Only the two cookie-specific profiles receive their own
// startup rules from prepareCookieRules. Regular profiles remain untouched.
// Global Privacy Control is a request to sites, not a block.
func prepareFirefox(dir string) error { return seedFirefox(dir, false) }

func seedFirefox(dir string, webOnly bool) error {
	path := filepath.Join(dir, "prefs.js")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return validProfileFile(path)
	}
	if err != nil {
		return err
	}
	// If BiDi clears a position, avoid falling back to OS or Wi-Fi location
	// providers in this dedicated profile.
	var extra string
	if webOnly {
		extra = "user_pref(\"permissions.default.geo\", 2);\n"
	}
	_, writeErr := file.WriteString(extra + "user_pref(\"geo.provider.ms-windows-location\", false);\nuser_pref(\"geo.provider.use_winrt\", false);\nuser_pref(\"geo.provider.use_corelocation\", false);\nuser_pref(\"geo.provider.use_geoclue\", false);\nuser_pref(\"geo.provider.network.url\", \"\");\n" +
		"user_pref(\"privacy.globalprivacycontrol.enabled\", true);\n" +
		"user_pref(\"datareporting.healthreport.uploadEnabled\", false);\n" +
		"user_pref(\"browser.shell.checkDefaultBrowser\", false);\n" +
		"user_pref(\"browser.aboutwelcome.enabled\", false);\n" +
		"user_pref(\"browser.startup.homepage_override.mstone\", \"ignore\");\n")
	if err = file.Close(); writeErr != nil {
		return writeErr
	}
	return err
}
