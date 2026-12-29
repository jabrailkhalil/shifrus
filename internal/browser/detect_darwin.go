//go:build darwin

package browser

import (
	"os"
	"path/filepath"
)

func Detect() []Browser {
	home, _ := os.UserHomeDir()
	roots := []string{"/Applications"}
	if home != "" {
		roots = append(roots, filepath.Join(home, "Applications"))
	}

	candidates := []struct {
		id      string
		name    string
		relPath string
	}{
		{"firefox", "Firefox", "Firefox.app/Contents/MacOS/firefox"},
		{"chrome", "Chrome", "Google Chrome.app/Contents/MacOS/Google Chrome"},
		{"yandex", "Yandex", "Yandex.app/Contents/MacOS/Yandex"},
		{"brave", "Brave", "Brave Browser.app/Contents/MacOS/Brave Browser"},
		{"edge", "Edge", "Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
		{"vivaldi", "Vivaldi", "Vivaldi.app/Contents/MacOS/Vivaldi"},
		{"opera", "Opera", "Opera.app/Contents/MacOS/Opera"},
		{"arc", "Arc", "Arc.app/Contents/MacOS/Arc"},
		{"chromium", "Chromium", "Chromium.app/Contents/MacOS/Chromium"},
	}

	seen := make(map[string]bool)
	var result []Browser
	for _, c := range candidates {
		for _, root := range roots {
			full := filepath.Join(root, c.relPath)
			if fileExists(full) && !seen[c.id] {
				seen[c.id] = true
				result = append(result, Browser{
					ID:   c.id,
					Name: c.name,
					Path: full,
				})
				break
			}
		}
	}
	return result
}
