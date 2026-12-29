package main

import (
	"encoding/binary"
	"errors"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// These are Windows' own last-access hints. A record is not proof of
// capture or transmission and a missing record is not proof of inactivity.
var activitySensors = []struct{ id, key string }{
	{"mic", "microphone"}, {"camera", "webcam"}, {"location", "location"}, {"capture", "graphicsCaptureProgrammatic"},
}

const activityRoot = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\`
const activityLookback = 7 * 24 * time.Hour

type sensorAccess struct {
	Sensor string `json:"sensor"`
	App    string `json:"app"`
	When   int64  `json:"when"`
}
type accessReport struct {
	Items   []sensorAccess `json:"items"`
	Partial bool           `json:"partial"`
}

var activityRead sync.Mutex

func serveActivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "forbidden", 403)
		return
	}
	if !activityRead.TryLock() {
		http.Error(w, "busy", 429)
		return
	}
	defer activityRead.Unlock()
	result := accessReport{Items: []sensorAccess{}}
	now := time.Now()
	for _, sensor := range activitySensors {
		if r.Context().Err() != nil {
			return
		}
		result.scan(activityRoot+sensor.key, sensor.id, now, false)
	}
	result.finish()
	writeJSON(w, http.StatusOK, result)
}

func (a *accessReport) finish() {
	sort.Slice(a.Items, func(i, j int) bool {
		x, y := a.Items[i], a.Items[j]
		if x.When != y.When {
			return x.When > y.When
		}
		if x.Sensor != y.Sensor {
			return x.Sensor < y.Sensor
		}
		return x.App < y.App
	})
	if len(a.Items) > 120 {
		a.Partial = true
		a.Items = a.Items[:120]
	}
}
func activityApp(raw string, desktop bool) string {
	if desktop {
		raw = raw[strings.LastIndexAny(raw, "#\\/")+1:]
		if !strings.HasSuffix(strings.ToLower(raw), ".exe") {
			return ""
		}
	} else if i := strings.LastIndexByte(raw, '_'); i > 0 {
		raw = raw[:i]
	}
	if strings.ContainsAny(raw, "#\\/:") || len(raw) > 255 {
		return ""
	}
	return safeDisplayName(raw)
}

func lastAccess(key syscall.Handle) (uint64, error) {
	name, _ := syscall.UTF16PtrFromString("LastUsedTimeStart")
	var buf [8]byte
	n := uint32(len(buf))
	var kind uint32
	err := syscall.RegQueryValueEx(key, name, nil, &kind, &buf[0], &n)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if n != 8 || kind != syscall.REG_QWORD {
		return 0, os.ErrInvalid
	}
	return binary.LittleEndian.Uint64(buf[:]), nil
}
func (a *accessReport) add(raw string, desktop bool, id string, ticks uint64, now time.Time) {
	const epochDifference = 116444736000000000
	if ticks <= epochDifference {
		return
	}
	unix := int64((ticks - epochDifference) / 10000000)
	if unix < now.Add(-activityLookback).Unix() || unix > now.Unix() {
		return
	}
	a.Items = append(a.Items, sensorAccess{id, activityApp(raw, desktop), unix / 60 * 60})
}
func (a *accessReport) scan(path, id string, now time.Time, desktop bool) {
	key, err := openPreference(syscall.HKEY_CURRENT_USER, path, syscall.KEY_ENUMERATE_SUB_KEYS|syscall.KEY_QUERY_VALUE|syscall.KEY_WOW64_64KEY)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return
	}
	if err != nil {
		a.Partial = true
		return
	}
	defer syscall.RegCloseKey(key)
	for i := uint32(0); i < 1024; i++ {
		var buf [512]uint16
		n := uint32(len(buf))
		err = syscall.RegEnumKeyEx(key, i, &buf[0], &n, nil, nil, nil, nil)
		if errors.Is(err, syscall.Errno(259)) {
			return
		} // ERROR_NO_MORE_ITEMS
		if err != nil {
			a.Partial = true
			return
		}
		name := syscall.UTF16ToString(buf[:n])
		if !desktop && strings.EqualFold(name, "NonPackaged") {
			a.scan(path+`\NonPackaged`, id, now, true)
			continue
		}
		sub, err := openPreference(key, name, syscall.KEY_QUERY_VALUE)
		if err != nil {
			a.Partial = true
			continue
		}
		stamp, err := lastAccess(sub)
		syscall.RegCloseKey(sub)
		if err != nil {
			a.Partial = true
			continue
		}
		a.add(name, desktop, id, stamp, now)
	}
	a.Partial = true
}
