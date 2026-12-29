//go:build linux

package browser

import "os/exec"

func Detect() []Browser {
	candidates := []struct {
		id   string
		name string
		bin  string
	}{
		{"firefox", "Firefox", "firefox"},
		{"firefox-esr", "Firefox", "firefox-esr"},
		{"chrome", "Chrome", "google-chrome"},
		{"yandex", "Yandex", "yandex-browser"},
		{"chromium", "Chromium", "chromium"},
		{"chromium-browser", "Chromium", "chromium-browser"},
		{"brave", "Brave", "brave-browser"},
		{"edge", "Edge", "microsoft-edge"},
		{"vivaldi", "Vivaldi", "vivaldi"},
		{"opera", "Opera", "opera"},
	}

	seen := make(map[string]bool)
	var result []Browser
	for _, c := range candidates {
		p, err := exec.LookPath(c.bin)
		if err == nil && p != "" && !seen[c.name] {
			seen[c.name] = true
			result = append(result, Browser{
				ID:   c.id,
				Name: c.name,
				Path: p,
			})
		}
	}
	return result
}
