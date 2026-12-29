package main

import (
	"encoding/binary"
	"errors"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// All data below is requested explicitly. No process enumeration, DNS lookups,
// disk cache, traffic inspection or background watcher.
type appConnections struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}
type connectionSummary struct {
	Apps    []appConnections `json:"apps"`
	Partial bool             `json:"partial"`
}

var snapshotLock sync.Mutex

var privacySettings = map[string]string{
	"general":     "ms-settings:privacy-general",
	"clipboard":   "ms-settings:clipboard",
	"startup":     "ms-settings:startupapps",
	"files":       "ms-settings:privacy-broadfilesystemaccess",
	"capture":     "ms-settings:privacy-graphicscaptureprogrammatic",
	"appinfo":     "ms-settings:privacy-appdiagnostics",
	"account":     "ms-settings:privacy-accountinfo",
	"camera":      "ms-settings:privacy-webcam",
	"mic":         "ms-settings:privacy-microphone",
	"location":    "ms-settings:privacy-location",
	"diagnostics": "ms-settings:privacy-feedback",
	"security":    "ms-settings:windowsdefender",
}

func servePCPrivacy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/privacy/")
	if action == "connections" {
		if !snapshotLock.TryLock() {
			http.Error(w, "busy", http.StatusTooManyRequests)
			return
		}
		defer snapshotLock.Unlock()
		result, err := snapshotConnections()
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	uri, ok := privacySettings[action]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !openPrivacySetting(uri) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Windows MIB_TCP[6]ROW_OWNER_PID. Count established connections to
// public addresses in either direction. Never return the IPs or PIDs.
func countTable(buf []byte, v6 bool, counts map[uint32]int) error {
	stride, state, remote, width, pid := 24, 0, 12, 4, 20
	if v6 {
		stride, state, remote, width, pid = 56, 48, 24, 16, 52
	}
	u32 := binary.LittleEndian.Uint32
	if len(buf) < 4 || uint64(u32(buf)) > uint64((len(buf)-4)/stride) {
		return errors.New("short TCP table")
	}
	n := int(u32(buf))
	for i := 0; i < n; i++ {
		row := buf[4+i*stride : 4+(i+1)*stride]
		if u32(row[state:]) != 5 {
			continue
		} // MIB_TCP_STATE_ESTAB
		addr, ok := netip.AddrFromSlice(row[remote : remote+width])
		addr = addr.Unmap()
		if !ok || !addr.IsGlobalUnicast() || addr.IsPrivate() || carrierNAT.Contains(addr) {
			continue
		}
		counts[u32(row[pid:])]++
	}
	return nil
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

func groupConnections(pids map[uint32]int, lookup func(uint32) string) []appConnections {
	totals := map[string]int{}
	for pid, n := range pids {
		name := lookup(pid)
		if i := strings.LastIndexAny(name, "/\\"); i != -1 {
			name = name[i+1:]
		}
		name = strings.Map(func(r rune) rune {
			if r < 32 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
				return -1
			}
			return r
		}, name)
		totals[name] += n
	}
	apps := make([]appConnections, 0, len(totals))
	for name, count := range totals {
		apps = append(apps, appConnections{name, count})
	}
	sort.Slice(apps, func(i, j int) bool {
		if apps[i].Count != apps[j].Count {
			return apps[i].Count > apps[j].Count
		}
		return apps[i].Name < apps[j].Name
	})
	return apps
}
