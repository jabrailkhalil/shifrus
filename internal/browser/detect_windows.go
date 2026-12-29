//go:build windows

package browser

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

func Detect() []Browser {
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")
	local := os.Getenv("LOCALAPPDATA")

	type entry struct {
		id    string
		name  string
		paths []string
	}

	join := func(base string, elems ...string) string {
		if base == "" {
			return ""
		}
		parts := append([]string{base}, elems...)
		return filepath.Join(parts...)
	}

	operaPaths := []string{
		join(local, "Programs", "Opera", "opera.exe"),
		join(pf, "Opera", "opera.exe"),
		join(pf86, "Opera", "opera.exe"),
	}
	if local != "" {
		if matches, err := filepath.Glob(filepath.Join(local, "Programs", "Opera", "*", "opera.exe")); err == nil && len(matches) > 0 {
			sort.Slice(matches, func(i, j int) bool { return versionLess(matches[i], matches[j]) })
			operaPaths = append(operaPaths, matches[len(matches)-1])
		}
	}

	candidates := []entry{
		{
			id:   "chrome",
			name: "Chrome",
			paths: []string{
				join(pf, "Google", "Chrome", "Application", "chrome.exe"),
				join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
				join(local, "Google", "Chrome", "Application", "chrome.exe"),
			},
		},
		{
			id:   "yandex",
			name: "Yandex",
			paths: []string{
				join(local, "Yandex", "YandexBrowser", "Application", "browser.exe"),
				join(pf, "Yandex", "YandexBrowser", "Application", "browser.exe"),
				join(pf86, "Yandex", "YandexBrowser", "Application", "browser.exe"),
			},
		},
		{
			id:   "edge",
			name: "Edge",
			paths: []string{
				join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
				join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
				join(local, "Microsoft", "Edge", "Application", "msedge.exe"),
			},
		},
		{
			id:   "brave",
			name: "Brave",
			paths: []string{
				join(pf, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				join(pf86, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				join(local, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			},
		},
		{
			id:   "vivaldi",
			name: "Vivaldi",
			paths: []string{
				join(local, "Vivaldi", "Application", "vivaldi.exe"),
				join(pf, "Vivaldi", "Application", "vivaldi.exe"),
				join(pf86, "Vivaldi", "Application", "vivaldi.exe"),
			},
		},
		{
			id:    "opera",
			name:  "Opera",
			paths: operaPaths,
		},
		{"firefox", "Firefox", []string{join(local, "Mozilla Firefox", "firefox.exe"), join(pf, "Mozilla Firefox", "firefox.exe"), join(pf86, "Mozilla Firefox", "firefox.exe")}},
		{"cent", "Cent Browser", []string{join(local, "CentBrowser", "Application", "chrome.exe"), join(pf, "CentBrowser", "Application", "chrome.exe"), join(pf86, "CentBrowser", "Application", "chrome.exe")}},
		{"chromium", "Chromium", []string{join(local, "Chromium", "Application", "chrome.exe"), join(pf, "Chromium", "Application", "chrome.exe"), join(pf86, "Chromium", "Application", "chrome.exe")}},
		{"operagx", "Opera GX", []string{join(local, "Programs", "Opera GX", "opera.exe"), join(pf, "Opera GX", "opera.exe"), join(pf86, "Opera GX", "opera.exe")}},
	}

	var result []Browser
	for _, c := range candidates {
		seen := false
		for _, p := range c.paths {
			if p != "" && filepath.IsAbs(p) && fileExists(p) {
				seen = true
				result = append(result, Browser{
					ID:   c.id,
					Name: c.name,
					Path: p,
				})
				break
			}
		}
		if seen {
			continue
		}
		name := map[string]string{"chrome": "chrome.exe", "edge": "msedge.exe", "brave": "brave.exe", "opera": "opera.exe", "vivaldi": "vivaldi.exe", "yandex": "browser.exe", "chromium": "chromium.exe", "firefox": "firefox.exe", "cent": "chrome.exe"}[c.id]
		if name == "" {
			continue
		}
		for _, root := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
			path := appPath(root, name)
			if path == "" {
				continue
			}
			if item, err := Manual(path); err == nil && item.Family == c.id {
				result = append(result, Browser{ID: c.id, Name: c.name, Path: item.Path})
				break
			}
		}
	}
	return result
}

// App Paths stores executable paths, not shell commands. Ignore quoted
// arguments, network shares, and registrations for unrelated products.
func appPath(root syscall.Handle, exe string) string {
	name, _ := syscall.UTF16PtrFromString("SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\App Paths\\" + exe)
	var k syscall.Handle
	if err := syscall.RegOpenKeyEx(root, name, 0, syscall.KEY_QUERY_VALUE, &k); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(k)
	var typ uint32
	buf := make([]uint16, 32768)
	size := uint32(len(buf) * 2)
	if err := syscall.RegQueryValueEx(k, nil, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil || typ != syscall.REG_SZ || size%2 != 0 {
		return ""
	}
	raw := strings.Trim(strings.TrimSpace(syscall.UTF16ToString(buf[:size/2])), "\"")
	if !strings.EqualFold(filepath.Base(raw), exe) {
		return ""
	}
	return raw
}

func versionLess(a, b string) bool {
	split := func(p string) []string { return strings.Split(filepath.Base(filepath.Dir(p)), ".") }
	x, y := split(a), split(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		left, _ := strconv.Atoi(x[i])
		right, _ := strconv.Atoi(y[i])
		if left != right {
			return left < right
		}
	}
	return len(x) < len(y)
}
