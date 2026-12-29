//go:build windows || darwin

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

type firefoxManifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Path        string   `json:"path"`
	Allowed     []string `json:"allowed_extensions"`
}

func firefoxBytes(exe string) []byte {
	data, _ := json.Marshal(firefoxManifest{firefoxHostName, "Shifrus Firefox bridge", "stdio", exe, []string{firefoxExtension}})
	return data
}

type firefoxStatus struct {
	Registered bool   `json:"registered"`
	Connected  bool   `json:"connected"`
	State      string `json:"state"`
	Claude     string `json:"claude"`
	Stale      bool   `json:"stale,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (b *firefoxBridge) writeManifest(before string) error {
	dir := filepath.Dir(b.manifest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".firefox-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(firefoxBytes(b.exe))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if current, err := b.owner(); err != nil || current != before {
		return os.ErrInvalid
	}
	if before == "" {
		return createFirefoxManifest(f.Name(), b.manifest)
	}
	return os.Rename(f.Name(), b.manifest)
}

// A quick remove/re-register between host polls must disconnect the old
// client even if the new manifest points at exactly the same executable.
func (b *firefoxBridge) manifestGeneration() int64 {
	metadata, err := os.Stat(b.manifest)
	if err != nil {
		return 0
	}
	return metadata.ModTime().UnixNano()
}

func (b *firefoxBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "forbidden", 403)
		return
	}
	action := firefoxField(http.MaxBytesReader(w, r.Body, 128), "action")
	if action != "register" && action != "remove" && action != "status" {
		writeJSON(w, 400, firefoxStatus{Error: "invalid"})
		return
	}
	result := b.action(action)
	code := 200
	if result.Error != "" {
		code = 409
	}
	writeJSON(w, code, result)
}

func (b *firefoxBridge) bridgeStatus(keyed, stale bool) firefoxStatus {
	status := firefoxStatus{Registered: keyed && !stale, Stale: stale}
	if status.Registered {
		b.generation = b.manifestGeneration()
		if b.generation == 0 {
			return firefoxStatus{Error: "conflict"}
		}
		ack := b.acknowledged()
		status.State, status.Claude = ack.State, ack.Claude
		status.Connected = status.State != ""
	}
	return status
}
