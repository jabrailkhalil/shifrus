//go:build darwin || windows || linux

package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
)

// One immutable icon per verified browser ID. Replacing the bundle, moving it
// from /Applications to ~/Applications or upgrading its files invalidates it.
type macIconEntry struct {
	path  string
	files [3]os.FileInfo
	png   []byte
}

type macIconCache struct {
	mu      sync.Mutex
	entries map[string]macIconEntry
}

func (item macIconEntry) current(executable string) bool {
	if item.path != executable {
		return false
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(executable)))
	for i, path := range [...]string{app, filepath.Join(app, "Contents", "Info.plist"), executable} {
		st, err := os.Lstat(path)
		old := item.files[i]
		if err != nil || old == nil || !os.SameFile(old, st) || old.Size() != st.Size() || !old.ModTime().Equal(st.ModTime()) ||
			old.Mode() != st.Mode() {
			return false
		}
	}
	return true
}

func (cache *macIconCache) get(b Browser, roots []string, read macReader, load func(string) []byte) []byte {
	// At most ten possible keys, even when called with a forged browser ID.
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !verifyMacBrowser(b, roots, read) {
		return nil
	}
	if entry, ok := cache.entries[b.ID]; ok && entry.current(b.Path) {
		return bytes.Clone(entry.png)
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(b.Path)))
	entry := macIconEntry{path: b.Path}
	for i, path := range [...]string{app, filepath.Join(app, "Contents", "Info.plist"), b.Path} {
		st, err := os.Lstat(path)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		entry.files[i] = st
	}
	data := load(app)
	if len(data) == 0 || len(data) > 128<<10 || !entry.current(b.Path) || !verifyMacBrowser(b, roots, read) {
		return nil
	}
	if cache.entries == nil {
		cache.entries = make(map[string]macIconEntry)
	}
	entry.png = bytes.Clone(data)
	cache.entries[b.ID] = entry
	return data
}
