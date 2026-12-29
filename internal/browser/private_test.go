package browser

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPrivateProfileUsesDedicatedBrowserMode(t *testing.T) {
	for _, test := range []struct{ id, family, mode string }{
		{"firefox", "", "-private-window"},
		{"manual-firefox-1", "firefox", "-private-window"},
		{"chrome", "", "--incognito"},
		{"edge", "", "--inprivate"},
		{"manual-edge-1", "edge", "--inprivate"},
	} {
		t.Run(test.id, func(t *testing.T) {
			parent := t.TempDir()
			profile := filepath.Join(parent, "private-profiles", "block-all", test.id)
			b := Browser{ID: test.id, Family: test.family}
			var argv []string
			_, err := launchPrivateIn(b, parent, func(got Browser, args []string, tz string) (*Process, error) {
				if got.ID != b.ID || tz != "" {
					t.Fatal("wrong browser or timezone override")
				}
				argv = args
				return nil, nil
			})
			if (err == ErrPrivateDisabled || err == ErrPrivateUnsupported) && argv == nil {
				return // Never launch when blocked by the machine's own policy.
			}
			if err != nil || !slices.Contains(argv, test.mode) || !slices.Contains(argv, "about:blank") {
				t.Fatal(argv, err)
			}
			if strings.Contains(strings.Join(argv, " "), "remote-debugging") {
				t.Fatal("private mode must not open a control interface")
			}
			if b.Firefox() {
				if !slices.Equal(argv, []string{"-no-remote", "-profile", profile, "-private-window", "about:blank"}) {
					t.Fatal(argv)
				}
				if _, err := os.Stat(filepath.Join(profile, "prefs.js")); err != nil {
					t.Fatal(err)
				}
			} else if !slices.Contains(argv, "--user-data-dir="+profile) || !slices.Contains(argv, "--profile-directory=Default") {
				t.Fatal("shared profile", argv)
			}
		})
	}
}

func TestPrivateCookieRulesRepeatAndRejectExternalEdits(t *testing.T) {
	for _, family := range []string{"chrome", "edge", "firefox"} {
		for _, mode := range []string{"block-all", "site-only"} {
			t.Run(family+"/"+mode, func(t *testing.T) {
				parent := t.TempDir()
				profile := filepath.Join(parent, "private-profiles", mode, family)
				if err := os.MkdirAll(profile, 0700); err != nil {
					t.Fatal(err)
				}
				firefox, site := family == "firefox", mode == "site-only"
				// Check the exact proposed preferences even on managed test PCs
				// whose own policies prohibit opening private windows.
				for i := 0; i < 2; i++ {
					if err := prepareCookieRules(profile, firefox, site); err != nil {
						t.Fatal(err)
					}
				}
				path := filepath.Join(profile, "Default", "Preferences")
				n := "2"
				if site {
					n = "1"
				}
				needle := "\"cookies\":" + n
				if firefox {
					path = filepath.Join(profile, "user.js")
					needle = "\"network.cookie.cookieBehavior.pbmode\", " + n
				}
				data, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(data), needle) {
					t.Fatal("unexpected cookie policy", err)
				}
				if err := prepareCookieRules(profile, firefox, !site); err != ErrPrivateUnsupported {
					t.Fatal("wrong policy accepted")
				}
				edited := []byte("{}")
				if err := os.WriteFile(path, edited, 0600); err != nil {
					t.Fatal(err)
				}
				if err := prepareCookieRules(profile, firefox, site); err != ErrPrivateUnsupported {
					t.Fatal("ignored edited preferences")
				}
				if after, err := os.ReadFile(path); err != nil || !slices.Equal(after, edited) {
					t.Fatal("preferences overwritten")
				}
			})
		}
	}
}

func TestPrivateCookieModesCannotMixDirectories(t *testing.T) {
	dir := t.TempDir()
	b := Browser{ID: "chrome"}
	var paths []string
	for _, site := range []bool{false, true} {
		_, err := launchCookieProfile(b, dir, site, func(_ Browser, args []string, _ string) (*Process, error) {
			paths = append(paths, args[0])
			return nil, nil
		})
		if err == ErrPrivateDisabled || err == ErrPrivateUnsupported {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"--user-data-dir=" + filepath.Join(dir, "private-profiles", "block-all", "chrome"), "--user-data-dir=" + filepath.Join(dir, "private-profiles", "site-only", "chrome")}
	if !slices.Equal(paths, want) {
		t.Fatal("shared cookie directory", paths)
	}
	for _, id := range []string{"brave", "yandex", "operagx", "chrome-other"} {
		if _, err := launchCookieProfile(Browser{ID: id}, dir, false, nil); err != ErrPrivateUnsupported {
			t.Fatal("unverified browser started", id)
		}
	}
}

func TestPrivateProfileRejectsUnknownBrowsersAndPaths(t *testing.T) {
	base := t.TempDir()
	for _, id := range []string{"", "..", "/", "../other", "bad\\path", "ab:", "bad."} {
		_, err := launchPrivateIn(Browser{ID: id, Family: "chrome"}, base, nil)
		if err == nil {
			t.Fatal("invalid ID accepted", id)
		}
	}
	if _, err := launchPrivateIn(Browser{ID: "unrecognized"}, base, nil); err == nil {
		t.Fatal("unknown browser")
	}
}
