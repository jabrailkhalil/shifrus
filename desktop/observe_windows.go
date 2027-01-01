package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type netProgram struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Token string `json:"token,omitempty"`
}
type netView struct {
	Apps     []netProgram `json:"apps"`
	New      []string     `json:"recent"`
	Watching bool         `json:"watching"`
	Partial  bool         `json:"partial"`
}
type connectionMonitor struct {
	sync.Mutex
	snapshot func() (map[string]int, bool, error)
	paths    map[string]string
	seen     map[[32]byte]bool
	recent   []string
	baseline map[string]startupEntry
	expires  time.Time
	ru       bool
}

func newConnectionMonitor() *connectionMonitor {
	return &connectionMonitor{snapshot: func() (map[string]int, bool, error) {
		snapshotLock.Lock()
		defer snapshotLock.Unlock()
		counts, partial, err := tcpCounts()
		totals := map[string]int{}
		for pid, n := range counts {
			totals[connectionOwner(pid)] += n
		}
		return totals, partial, err
	}}
}

func (m *connectionMonitor) resolve(token string) string {
	m.Lock()
	defer m.Unlock()
	if token == "" || time.Now().After(m.expires) {
		return ""
	}
	return m.paths[token]
}

func (m *connectionMonitor) note(paths map[string]int, first bool) int {
	added := 0
	for path := range paths {
		if path == "" {
			continue
		}
		id := sha256.Sum256([]byte(strings.ToLower(path)))
		if m.seen[id] || len(m.seen) >= 8192 {
			continue
		}
		m.seen[id] = true
		if !first {
			added++
			m.recent = append([]string{safeDisplayName(filepath.Base(path))}, m.recent...)
			if len(m.recent) > 12 {
				m.recent = m.recent[:12]
			}
		}
	}
	return added
}

func (m *connectionMonitor) run(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			m.Lock()
			if now.After(m.expires) {
				m.paths = nil
			}
			if m.seen != nil {
				paths, _, err := m.snapshot()
				if err == nil && m.note(paths, false) > 0 {
					noticeNetwork(m.ru)
				}
			}
			m.Unlock()
		}
	}
}

// Notify without putting process names or paths on the lock screen.
func noticeNetwork(ru bool) {
	t := activeTray.Load()
	if t == nil || !trayAvailable() {
		return
	}
	icon := trayIcon{hwnd: t.icon.hwnd, id: 1, flags: 16, infoFlags: 1}
	icon.size = uint32(unsafe.Sizeof(icon))
	msg := "New app observed online. Open Connections to review."
	if ru {
		msg = "Замечено новое приложение в сети. Откройте «Подключения»."
	}
	copy(icon.title[:], syscall.StringToUTF16("Shifrus"))
	copy(icon.info[:], syscall.StringToUTF16(msg))
	trayNotify(trayModify, &icon)
}

func (m *connectionMonitor) view(paths map[string]int, partial bool) netView {
	m.paths = map[string]string{}
	m.expires = time.Now().Add(5 * time.Minute)
	result := netView{Apps: []netProgram{}, Watching: m.seen != nil, Partial: partial, New: m.recent}
	for path, n := range paths {
		app := netProgram{Count: n}
		if path != "" {
			app.Name = safeDisplayName(filepath.Base(path))
			if strings.EqualFold(filepath.Ext(path), ".exe") && filepath.IsAbs(path) {
				if token, e := generateSecretHex(16); e == nil {
					m.paths[token] = path
					app.Token = token
				}
			}
		}
		result.Apps = append(result.Apps, app)
	}
	sort.Slice(result.Apps, func(i, j int) bool {
		a, b := result.Apps[i], result.Apps[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Name < b.Name
	})
	return result
}

func (m *connectionMonitor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q, ok := reviewInput(w, r)
	if !ok {
		return
	}
	m.Lock()
	defer m.Unlock()
	switch q.Action {
	case "startup":
		items, partial := readStartup()
		first := m.baseline == nil
		if first && !partial {
			m.baseline = items
		}
		writeJSON(w, 200, map[string]any{"first": first, "partial": partial, "items": startupDiff(m.baseline, items, partial)})
		return
	case "resetStartup":
		m.baseline = nil
		writeJSON(w, 200, true)
		return
	case "status":
		writeJSON(w, 200, netView{Watching: m.seen != nil, New: m.recent})
		return
	case "stop":
		m.seen = nil
		m.recent = nil
		m.paths = nil
		writeJSON(w, 200, netView{})
		return
	case "start", "connections":
		paths, partial, err := m.snapshot()
		if err != nil {
			http.Error(w, "snapshot", 503)
			return
		}
		if q.Action == "start" && m.seen == nil {
			m.ru = q.RU
			m.seen = map[[32]byte]bool{}
			m.recent = nil
			m.note(paths, true)
		}
		if m.seen != nil {
			m.note(paths, false)
		}
		writeJSON(w, 200, m.view(paths, partial))
	default:
		http.Error(w, "invalid", 400)
	}
}

type startupEntry struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Change string `json:"change,omitempty"`
	digest [32]byte
}

func startupDiff(before, now map[string]startupEntry, partial bool) []startupEntry {
	changes := make([]startupEntry, 0, len(now))
	for id, entry := range now {
		if old, ok := before[id]; ok {
			if old.digest != entry.digest {
				entry.Change = "changed"
			}
		} else if before != nil {
			entry.Change = "new"
		}
		changes = append(changes, entry)
	}
	if !partial {
		for id, entry := range before {
			if _, ok := now[id]; !ok {
				entry.Change = "removed"
				changes = append(changes, entry)
			}
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		a, b := changes[i], changes[j]
		if (a.Change == "") != (b.Change == "") {
			return a.Change != ""
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Source < b.Source
	})
	return changes
}

// Registry command lines can contain personal arguments. Only compare digests
// in memory. Never expand or execute the stored string.
func startupValues(root syscall.Handle, view uint32, location, source string, items map[string]startupEntry) bool {
	var key syscall.Handle
	err := syscall.RegOpenKeyEx(root, syscall.StringToUTF16Ptr(location), 0, syscall.KEY_QUERY_VALUE|view, &key)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return true
	}
	if err != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	enum := registryLib.NewProc("RegEnumValueW")
	name := make([]uint16, 16384)
	data := make([]byte, 65536)
	for i := 0; i < 2048; i++ {
		n, size := uint32(len(name)), uint32(len(data))
		var kind uint32
		rc, _, _ := enum.Call(uintptr(key), uintptr(i), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&n)), 0, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)))
		if rc == 259 {
			return true
		}
		if rc != 0 {
			return false
		}
		if kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ {
			continue
		}
		label := syscall.UTF16ToString(name[:n])
		items[source+"/"+strings.ToLower(label)] = startupEntry{Name: safeDisplayName(label), Source: source, digest: sha256.Sum256(data[:size])}
	}
	return false
}

func readStartup() (map[string]startupEntry, bool) {
	items := map[string]startupEntry{}
	partial := false
	for _, bucket := range []string{"Run", "RunOnce"} {
		key := `Software\Microsoft\Windows\CurrentVersion\` + bucket
		for _, v := range []struct {
			root   syscall.Handle
			view   uint32
			prefix string
		}{
			{syscall.HKEY_CURRENT_USER, 0, "HKCU"}, {syscall.HKEY_LOCAL_MACHINE, syscall.KEY_WOW64_64KEY, "HKLM"}, {syscall.HKEY_LOCAL_MACHINE, syscall.KEY_WOW64_32KEY, "HKLM32"},
		} {
			if !startupValues(v.root, v.view, key, v.prefix+" · "+bucket, items) {
				partial = true
			}
		}
	}
	for id, source := range map[uintptr]string{7: "Startup", 24: "Common Startup"} {
		dir := reviewFolder(id)
		if !unredirected(dir) {
			partial = true
			continue
		}
		entries, e := os.ReadDir(dir)
		if e != nil {
			partial = true
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || strings.EqualFold(entry.Name(), "desktop.ini") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				partial = true
				continue
			}
			stamp := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
			items[source+"/"+strings.ToLower(entry.Name())] = startupEntry{Name: safeDisplayName(entry.Name()), Source: source, digest: sha256.Sum256([]byte(stamp))}
		}
	}
	return items, partial
}
