package main

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func macPaths() ([]*macLink, string) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil, ""
	}
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		return nil, ""
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, ""
	}
	sum := sha256.Sum256([]byte(exe))
	socket := filepath.Join(home, "Library", "Caches", firefoxHostName, fmt.Sprintf("%x.sock", sum[:8]))
	return macLinks(home, exe), socket
}

func privateMacDir(dir string) bool {
	st, err := os.Lstat(dir)
	return err == nil && st.IsDir() && st.Mode().Perm()&0077 == 0 && st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

// Invoked before UI startup. Never print diagnostics to the native stream.
func firefoxNativeEntry(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	if len(args) > 2 {
		return true
	}
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		st, e := f.Stat()
		if e != nil || st.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 {
			return true
		}
	}
	links, socket := macPaths()
	if links == nil || !privateMacDir(filepath.Dir(socket)) {
		return true
	}
	// comm prints only the executable name, never the browser's arguments.
	parent, err := exec.Command("/bin/ps", "-ww", "-p", strconv.Itoa(os.Getppid()), "-o", "comm=").Output()
	if err != nil {
		return true
	}
	index := macCaller(links, strings.TrimSpace(string(parent)), args)
	if index < 0 || !links[index].action("status").Registered {
		return true
	}
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return true
	}
	defer c.Close()
	_ = macRelay(c, index, os.Stdin, os.Stdout)
	return true
}

// Keep the socket local to this user and binary. An exclusive lock allows
// stale socket cleanup after a crash without displacing a running panel.
func macListen(socket string) (net.Listener, func(), error) {
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0700); err != nil || !privateMacDir(dir) {
		return nil, nil, os.ErrPermission
	}
	f, err := os.OpenFile(socket+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, nil, err
	}
	if st, err := os.Lstat(socket); err == nil {
		if st.Mode()&os.ModeSocket == 0 || os.Remove(socket) != nil {
			f.Close()
			return nil, nil, os.ErrExist
		}
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return l, func() { l.Close(); f.Close() }, nil
}

func registerMacBridge(mux *http.ServeMux) func() {
	links, socket := macPaths()
	if links != nil {
		if l, closeListener, e := macListen(socket); e == nil {
			for _, link := range links {
				mux.Handle("/api/"+link.family, link)
			}
			go macServe(l, links)
			return func() { stopMacLinks(links); closeListener() }
		}
	}
	for _, spec := range macFamilies {
		mux.HandleFunc("/api/"+spec.family, func(w http.ResponseWriter, r *http.Request) {
			serveBridgeAction(w, r, func(string) firefoxStatus { return firefoxStatus{Error: "unavailable"} })
		})
	}
	return func() {}
}
