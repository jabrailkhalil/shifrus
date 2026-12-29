package main

import (
	"encoding/xml"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// No uploaded file paths. The user manually places files in a freshly
// created, read-only share and starts the .wsb file in Windows Explorer.
type sandboxConfig struct {
	XMLName   xml.Name     `xml:"Configuration"`
	Network   string       `xml:"Networking"`
	Clipboard string       `xml:"ClipboardRedirection"`
	Audio     string       `xml:"AudioInput"`
	Camera    string       `xml:"VideoInput"`
	Printer   string       `xml:"PrinterRedirection"`
	GPU       string       `xml:"VGpu"`
	Share     sandboxShare `xml:"MappedFolders>MappedFolder"`
}
type sandboxShare struct {
	Host     string `xml:"HostFolder"`
	Guest    string `xml:"SandboxFolder"`
	ReadOnly bool   `xml:"ReadOnly"`
}

func createWorkspace(local string) (string, error) {
	if !filepath.IsAbs(local) || strings.HasPrefix(local, `\\`) || strings.Contains(local, "%") {
		return "", os.ErrInvalid
	}
	base := filepath.Join(local, "shifrus", "offline")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil || !strings.EqualFold(filepath.Clean(base), realBase) {
		return "", os.ErrInvalid
	}
	root, err := os.MkdirTemp(base, "session-")
	if err != nil {
		return "", err
	}
	input := filepath.Join(root, "Input")
	config := filepath.Join(root, "Shifrus-Offline.wsb")
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(config)
			_ = os.Remove(input)
			_ = os.Remove(root)
		}
	}()
	if err = os.Mkdir(input, 0700); err != nil {
		return "", err
	}
	data, err := xml.MarshalIndent(sandboxConfig{
		Network: "Disable", Clipboard: "Disable", Audio: "Disable", Camera: "Disable",
		Printer: "Disable", GPU: "Disable",
		Share: sandboxShare{Host: input, Guest: `C:\Users\WDAGUtilityAccount\Desktop\Input`, ReadOnly: true},
	}, "", "  ")
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(config, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	ok = true
	return root, nil
}

type offlineFolder struct{}

func (s *offlineFolder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// Never give a new session access to a previous session's input files.
	local, err := os.UserCacheDir()
	var dir string
	if err == nil {
		dir, err = createWorkspace(local)
	}
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	opened := openPrivacySetting(dir)
	writeJSON(w, http.StatusOK, map[string]any{"opened": opened, "directory": dir})
}
