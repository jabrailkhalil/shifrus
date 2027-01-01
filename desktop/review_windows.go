package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Browser-originated requests can reference a local selection by token, never
// by a path. Only the native picker and the process snapshot supply paths.
type reviewRequest struct {
	Action   string `json:"action"`
	RU       bool   `json:"ru"`
	Token    string `json:"token"`
	Hash     string `json:"hash"`
	Key      string `json:"key"`
	Remember bool   `json:"remember"`
}

func reviewInput(w http.ResponseWriter, r *http.Request) (reviewRequest, bool) {
	var q reviewRequest
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
		http.Error(w, "forbidden", 403)
		return q, false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid", 400)
		return q, false
	}
	return q, true
}

type fileCard struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Hash      string `json:"hash"`
	Signature string `json:"signature"`
	Publisher string `json:"publisher,omitempty"`
	Token     string `json:"token"`
}
type reviewChoice struct {
	path string
	card fileCard
	info os.FileInfo
}
type fileReview struct {
	sync.Mutex
	picker     func(bool) (string, error)
	monitor    *connectionMonitor
	choice     reviewChoice
	timer      *time.Timer
	client     *http.Client
	key        string
	persistent bool
	calls      []time.Time
}

func newFileReview(picker func(bool) (string, error)) *fileReview {
	key, _ := readVTKey(vtVaultName)
	return &fileReview{picker: picker, monitor: newConnectionMonitor(), key: key, persistent: key != "", client: &http.Client{
		Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func lockedReviewFile(path string) (*os.File, error) {
	if !unredirected(path) || !filepath.IsLocal(filepath.Base(path)) {
		return nil, os.ErrInvalid
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

func digestFile(ctx context.Context, f *os.File) (string, error) {
	h := sha256.New()
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func inspectSelection(ctx context.Context, path string) (reviewChoice, error) {
	var c reviewChoice
	f, err := lockedReviewFile(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return c, err
	}
	hash, err := digestFile(ctx, f)
	if err != nil {
		return c, err
	}
	token, err := generateSecretHex(24)
	if err != nil {
		return c, err
	}
	signature, publisher := "unsupported", ""
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".dll", ".sys", ".ocx", ".scr", ".cpl":
		signature, publisher = reviewSignature(f)
	}
	c.path = path
	c.info = info
	c.card = fileCard{safeDisplayName(info.Name()), info.Size(), hash, signature, publisher, token}
	return c, nil
}

func (c reviewChoice) reopen(ctx context.Context) (*os.File, error) {
	f, err := lockedReviewFile(c.path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && os.SameFile(info, c.info) && info.Size() == c.card.Size {
		if hash, e := digestFile(ctx, f); e == nil && hash == c.card.Hash {
			return f, nil
		}
	}
	f.Close()
	return nil, os.ErrInvalid
}

func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func (s *fileReview) clear() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.choice = reviewChoice{}
}
func (s *fileReview) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q, ok := reviewInput(w, r)
	if !ok {
		return
	}
	fail := func(reason string) { writeJSON(w, 200, map[string]string{"error": reason}) }
	if q.Action == "health" {
		writeJSON(w, 200, protectionStatus())
		return
	}
	if !s.TryLock() {
		fail("busy")
		return
	}
	defer s.Unlock()
	ctx := r.Context()
	switch q.Action {
	case "choose", "inspectApp", "dropped":
		s.clear()
		var c reviewChoice
		var err error
		if q.Action == "dropped" {
			if !validDigest(q.Hash) {
				fail("file")
				return
			}
			c.card.Hash = strings.ToLower(q.Hash)
			c.card.Token, err = generateSecretHex(24)
			c.card.Signature = "dropped"
		} else {
			var path string
			if q.Action == "choose" {
				path, err = s.picker(q.RU)
			} else {
				path = s.monitor.resolve(q.Token)
				if path == "" {
					fail("changed")
					return
				}
			}
			if err != nil {
				fail("file")
				return
			}
			if path == "" || ctx.Err() != nil {
				fail("cancel")
				return
			}
			c, err = inspectSelection(ctx, path)
		}
		if err != nil || ctx.Err() != nil {
			fail("file")
			return
		}
		s.choice = c
		token := c.card.Token
		s.timer = time.AfterFunc(10*time.Minute, func() {
			s.Lock()
			defer s.Unlock()
			if s.choice.card.Token == token {
				s.clear()
			}
		})
		writeJSON(w, 200, c.card)
	case "clear":
		if q.Token != "" && q.Token == s.choice.card.Token {
			s.clear()
		}
		writeJSON(w, 200, true)
	case "account", "register":
		link := "https://www.virustotal.com/gui/my-apikey"
		if q.Action == "register" {
			link = "https://www.virustotal.com/gui/join-us"
		}
		if !openPrivacySetting(link) {
			fail("open")
			return
		}
		writeJSON(w, 200, true)
	case "setKey", "forgetKey", "keyStatus":
		if q.Action != "keyStatus" {
			if q.Action == "forgetKey" {
				q.Key = ""
				q.Remember = false
			} else if !validDigest(q.Key) {
				fail("key")
				return
			}
			save := ""
			if q.Remember {
				save = q.Key
			}
			if (q.Remember || s.persistent || q.Action == "forgetKey") && storeVTKey(vtVaultName, save) != nil {
				fail("storage")
				return
			}
			s.key = q.Key
			s.persistent = q.Remember
		}
		writeJSON(w, 200, map[string]bool{"configured": s.key != "", "saved": s.persistent})
	case "report", "lookup", "defender", "amsi":
		c := s.choice
		if q.Token == "" || q.Token != c.card.Token {
			fail("changed")
			return
		}
		var selected *os.File
		if c.path != "" {
			f, err := c.reopen(ctx)
			if err != nil {
				s.clear()
				fail("changed")
				return
			}
			selected = f
			defer selected.Close()
		}
		if ctx.Err() != nil {
			return
		}
		switch q.Action {
		case "report":
			if !openPrivacySetting("https://www.virustotal.com/gui/file/" + c.card.Hash + "/detection") {
				fail("open")
				return
			}
			writeJSON(w, 200, true)
		case "defender", "amsi":
			if c.path == "" {
				fail("file")
				return
			}
			result := "unavailable"
			if q.Action == "amsi" {
				result = amsiCheck(selected, c.card.Size)
			} else if defenderService() == "running" {
				result = defenderReview(selected)
			}
			writeJSON(w, 200, map[string]string{"scan": result})
		case "lookup":
			if selected != nil {
				selected.Close()
			}
			if !validDigest(s.key) {
				fail("key")
				return
			}
			now := time.Now()
			for len(s.calls) > 0 && now.Sub(s.calls[0]) >= time.Minute {
				s.calls = s.calls[1:]
			}
			if len(s.calls) >= 4 {
				fail("quota")
				return
			}
			s.calls = append(s.calls, now)
			result, err := lookupVT(ctx, s.client, s.key, c.card.Hash)
			if err != nil {
				fail(err.Error())
				return
			}
			writeJSON(w, 200, result)
		}
	default:
		http.Error(w, "invalid", 400)
	}
}

type vtSummary struct {
	Date  int64 `json:"last_analysis_date"`
	Stats struct {
		Bad         int `json:"malicious"`
		Suspicious  int `json:"suspicious"`
		Unknown     int `json:"undetected"`
		Harmless    int `json:"harmless"`
		Failed      int `json:"failure"`
		Timeout     int `json:"timeout"`
		Unsupported int `json:"type-unsupported"`
		Confirmed   int `json:"confirmed-timeout"`
	} `json:"last_analysis_stats"`
}

func lookupVT(ctx context.Context, client *http.Client, key, hash string) (vtSummary, error) {
	var empty vtSummary
	if !validDigest(hash) || !validDigest(key) {
		return empty, errors.New("key")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://www.virustotal.com/api/v3/files/"+hash, nil)
	if err != nil {
		return empty, errors.New("network")
	}
	req.Header.Set("x-apikey", key)
	res, err := client.Do(req)
	if err != nil {
		return empty, errors.New("network")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 404:
		return empty, errors.New("unknown")
	case 429:
		return empty, errors.New("quota")
	case 401, 403:
		return empty, errors.New("key")
	case 200:
	default:
		return empty, errors.New("network")
	}
	var body struct {
		Data struct {
			ID         string
			Attributes vtSummary
		}
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil || json.Unmarshal(payload, &body) != nil || body.Data.ID != hash {
		return empty, errors.New("response")
	}
	a := body.Data.Attributes
	st := a.Stats
	if a.Date <= 0 || a.Date > time.Now().Add(24*time.Hour).Unix() {
		return empty, errors.New("response")
	}
	total := 0
	for _, n := range []int{st.Bad, st.Suspicious, st.Unknown, st.Harmless, st.Failed, st.Timeout, st.Unsupported, st.Confirmed} {
		if n < 0 || n > 10000 {
			return empty, errors.New("response")
		}
		total += n
	}
	if total == 0 {
		return empty, errors.New("unknown")
	}
	return a, nil
}
