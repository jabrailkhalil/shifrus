//go:build darwin || windows || linux

package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Keep the stable IDs used by the desktop and by Shifrus-owned profiles.
// Bundle IDs and executable names have to agree. A file named "firefox"
// outside of a Firefox application is not sufficient.
type macCandidate struct {
	id, name                        string
	names, identifiers, executables []string
}

var macCandidates = []macCandidate{
	{"firefox", "Firefox", []string{"Firefox"}, []string{"org.mozilla.firefox"}, []string{"firefox", "firefox-bin"}},
	{"firefox-esr", "Firefox ESR", []string{"Firefox ESR", "FirefoxESR"}, []string{"org.mozilla.firefox", "org.mozilla.firefoxesr"}, []string{"firefox", "firefox-bin"}},
	{"chrome", "Chrome", []string{"Google Chrome", "Chrome"}, []string{"com.google.Chrome"}, []string{"Google Chrome"}},
	{"yandex", "Yandex", []string{"Yandex", "Yandex Browser"}, []string{"ru.yandex.desktop.yandex-browser"}, []string{"Yandex", "Yandex Browser"}},
	{"brave", "Brave", []string{"Brave Browser", "Brave"}, []string{"com.brave.Browser"}, []string{"Brave Browser"}},
	{"edge", "Edge", []string{"Microsoft Edge", "Edge"}, []string{"com.microsoft.edgemac"}, []string{"Microsoft Edge"}},
	{"vivaldi", "Vivaldi", []string{"Vivaldi"}, []string{"com.vivaldi.Vivaldi"}, []string{"Vivaldi"}},
	{"opera", "Opera", []string{"Opera"}, []string{"com.operasoftware.Opera"}, []string{"Opera"}},
	{"arc", "Arc", []string{"Arc"}, []string{"company.thebrowser.Browser"}, []string{"Arc"}},
	{"chromium", "Chromium", []string{"Chromium", "Ungoogled Chromium"}, []string{"org.chromium.Chromium", "io.ungoogled-software.ungoogled-chromium"}, []string{"Chromium"}},
}

type macInfo struct {
	identifier, executable, packageType string
}

type macReader func(string) (macInfo, error)

func macBundle(root, name string, candidate macCandidate, read macReader) (Browser, bool) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || !slices.Contains(candidate.names, name) {
		return Browser{}, false
	}
	app := filepath.Join(root, name+".app")
	contents := filepath.Join(app, "Contents")
	bin := filepath.Join(contents, "MacOS")
	for _, dir := range []string{root, app, contents, bin} {
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return Browser{}, false
		}
	}
	path := filepath.Join(contents, "Info.plist")
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > 4<<20 {
		return Browser{}, false
	}
	info, err := read(path)
	if err != nil || info.packageType != "APPL" || !slices.Contains(candidate.identifiers, info.identifier) ||
		!slices.Contains(candidate.executables, info.executable) {
		return Browser{}, false
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || before.ModTime() != after.ModTime() {
		return Browser{}, false
	}
	exe := filepath.Join(bin, info.executable)
	st, err := os.Lstat(exe)
	if err != nil || !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode().Perm()&0111 == 0) {
		return Browser{}, false
	}
	return Browser{ID: candidate.id, Name: candidate.name, Path: exe}, true
}

func detectMac(roots []string, read macReader) []Browser {
	var found []Browser
nextBrowser:
	for _, candidate := range macCandidates {
		for _, root := range roots {
			for _, name := range candidate.names {
				if b, ok := macBundle(root, name, candidate, read); ok {
					found = append(found, b)
					continue nextBrowser
				}
			}
		}
	}
	return found
}

// Recheck only the selected installation. Do not silently substitute another
// copy (or a user profile) when the original has moved or been updated.
func verifyMacBrowser(b Browser, roots []string, read macReader) bool {
	if b.Custom || b.Family != "" || !filepath.IsAbs(b.Path) || filepath.Clean(b.Path) != b.Path {
		return false
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(b.Path)))
	root := filepath.Dir(app)
	if !slices.Contains(roots, root) {
		return false
	}
	for _, candidate := range macCandidates {
		if candidate.id == b.ID {
			actual, ok := macBundle(root, strings.TrimSuffix(filepath.Base(app), ".app"), candidate, read)
			return ok && actual.Path == b.Path
		}
	}
	return false
}
