package main

// The Mac panel owns all live state. Browser-started copies of the app only
// relay native frames between stdio and a private local socket.
import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var macFamilies = []struct{ family, directory, binary string }{
	{"firefox", "Mozilla", "firefox"},
	{"chrome", "Google/Chrome", "Google Chrome"},
	{"edge", "Microsoft Edge", "Microsoft Edge"},
}

type macLink struct {
	mu                          sync.Mutex
	family, base, manifest, exe string
	generation                  uint64
	stopping                    bool
	active                      sync.WaitGroup
	peers                       map[net.Conn]firefoxAck
}

func macLinks(home, exe string) []*macLink {
	base := filepath.Join(home, "Library", "Application Support")
	var links []*macLink
	for _, spec := range macFamilies {
		file := filepath.Join(base, filepath.FromSlash(spec.directory), "NativeMessagingHosts", firefoxHostName+".json")
		links = append(links, &macLink{family: spec.family, base: base, manifest: file, exe: exe, peers: make(map[net.Conn]firefoxAck)})
	}
	return links
}

func macCaller(links []*macLink, parent string, args []string) int {
	for i, spec := range macFamilies {
		if filepath.Base(parent) != spec.binary {
			continue
		}
		if spec.family == "firefox" {
			if len(args) == 2 && args[0] == links[i].manifest && args[1] == firefoxExtension {
				return i
			}
		} else if len(args) == 1 && args[0] == chromiumOrigin() {
			return i
		}
	}
	return -1
}

// Inspect every browser-specific directory without following redirects.
func (b *macLink) checkDirs(create bool) error {
	dir := filepath.Dir(b.manifest)
	rel, err := filepath.Rel(b.base, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return os.ErrInvalid
	}
	p := b.base
	for _, part := range append([]string{""}, strings.Split(rel, string(os.PathSeparator))...) {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if os.IsNotExist(err) && create {
			if err = os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
				return err
			}
			st, err = os.Lstat(p)
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return os.ErrInvalid
		}
	}
	return nil
}

func (b *macLink) owner() (string, error) {
	if err := b.checkDirs(false); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	st, err := os.Lstat(b.manifest)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16384 {
		return "", os.ErrInvalid
	}
	data, err := os.ReadFile(b.manifest)
	var m firefoxManifest
	if err != nil || json.Unmarshal(data, &m) != nil || !filepath.IsAbs(m.Path) || filepath.Clean(m.Path) != m.Path || !bytes.Equal(data, nativeManifest(b.family, m.Path)) {
		return "", os.ErrInvalid
	}
	return m.Path, nil
}

func (b *macLink) install(previous string) error {
	if err := b.checkDirs(true); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(b.manifest), ".shifrus-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(nativeManifest(b.family, b.exe))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if path, e := b.owner(); e != nil || path != previous {
		return os.ErrExist
	}
	if previous == "" {
		return os.Link(f.Name(), b.manifest)
	}
	return os.Rename(f.Name(), b.manifest)
}

func (b *macLink) action(action string) firefoxStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !filepath.IsAbs(b.exe) || !filepath.IsAbs(b.base) || strings.Contains(b.exe, "/AppTranslocation/") {
		return firefoxStatus{Error: "unsupported"}
	}
	owner, err := b.owner()
	if err != nil {
		return firefoxStatus{Error: "conflict"}
	}
	switch action {
	case "status":
	case "register":
		if owner != b.exe {
			if b.install(owner) != nil {
				return firefoxStatus{Error: "write"}
			}
			b.generation++
			clear(b.peers)
			owner = b.exe
		}
	case "remove":
		if owner != "" {
			if now, e := b.owner(); e != nil || now != owner || os.Remove(b.manifest) != nil {
				return firefoxStatus{Error: "write"}
			}
		}
		b.generation++
		clear(b.peers)
		return firefoxStatus{}
	default:
		return firefoxStatus{Error: "invalid"}
	}
	result := firefoxStatus{Registered: owner == b.exe, Stale: owner != "" && owner != b.exe}
	if result.Registered {
		for _, a := range b.peers {
			if a.State == "" {
				continue
			}
			if !result.Connected {
				result.Connected = true
				result.State = a.State
				result.Claude = a.Claude
				continue
			}
			if result.State != a.State {
				result.State = "blocked"
			}
			if result.Claude != a.Claude {
				result.Claude = "blocked"
			}
		}
	}
	return result
}

func (b *macLink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveBridgeAction(w, r, b.action)
}

// Registration is the user's per-browser switch. No profile history or
// acknowledgements survive disconnection. The local shield remains independent.
func (b *macLink) session(c net.Conn, poll, pulse time.Duration) {
	b.mu.Lock()
	if b.stopping {
		b.mu.Unlock()
		return
	}
	b.active.Add(1)
	defer b.active.Done()
	gen := b.generation
	b.mu.Unlock()
	current := func() (firefoxMode, bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		owner, e := b.owner()
		if e != nil || owner != b.exe || gen != b.generation {
			return firefoxMode{Removed: true}, false
		}
		if b.stopping {
			return firefoxMode{Quit: true}, false
		}
		return firefoxMode{Enabled: true, Claude: true}, true
	}
	ack := func(a firefoxAck) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if a.State == "" {
			delete(b.peers, c)
		} else if gen == b.generation {
			// A legacy reply without the filter state cannot confirm the full shield.
			if a.Claude == "" {
				a.Claude = "blocked"
			}
			b.peers[c] = a
		}
	}
	serveNative(c, c, current, poll, pulse, func() string { return b.family }, ack)
}

// Give all profiles the same bounded window to release desktop layers
// and pause the optional VPN clock before the panel exits.
func stopMacLinks(links []*macLink) {
	for _, b := range links {
		b.mu.Lock()
		b.stopping = true
		b.mu.Unlock()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, b := range links {
			b.active.Wait()
		}
	}()
	select {
	case <-done:
	case <-time.After(2800 * time.Millisecond):
	}
}

func macServe(l net.Listener, links []*macLink) {
	slots := make(chan struct{}, 64)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { c.Close(); <-slots }()
			var id [1]byte
			c.SetReadDeadline(time.Now().Add(3 * time.Second))
			if _, e := io.ReadFull(c, id[:]); e != nil || int(id[0]) >= len(links) {
				return
			}
			c.SetReadDeadline(time.Time{})
			links[id[0]].session(c, time.Second, firefoxPulse)
		}()
	}
}

func macRelay(c net.Conn, index int, in io.Reader, out io.Writer) error {
	if index < 0 || index >= len(macFamilies) {
		return os.ErrInvalid
	}
	if _, err := c.Write([]byte{byte(index)}); err != nil {
		return err
	}
	go func() { _, _ = io.Copy(c, in); c.Close() }()
	_, err := io.Copy(out, c)
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
