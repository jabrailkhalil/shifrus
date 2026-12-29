package browser

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestLocalProfilesHaveNoAutomationOrTimezoneFlags(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"firefox", "chrome"} {
		var args []string
		_, err := launchLocalIn(Browser{ID: id}, dir, func(b Browser, a []string, tz string) (*Process, error) {
			if tz != "" {
				t.Fatal("timezone override")
			}
			args = a
			return nil, nil
		})
		profile := filepath.Join(dir, "local-profiles", id)
		want := []string{"--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check", "--disable-fre", "about:blank"}
		if id == "firefox" {
			want = []string{"-no-remote", "-profile", profile, "about:blank"}
		}
		if err != nil || !reflect.DeepEqual(args, want) {
			t.Fatalf("%v %v", err, args)
		}
	}
}
