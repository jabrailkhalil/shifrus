package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"shifrus/desktop/web"
	"shifrus/internal/browser"
	"shifrus/internal/cdp"
	"shifrus/internal/geo"
	"shifrus/internal/updater"
)

var appVersion = "dev"
var smokeUI bool

func hasDesktopPrivacy() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

const (
	geoPollRunningInterval = 15 * time.Second
)

type profileSession interface {
	Connected() bool
	ActiveSessions() int
	LastError() string
	UpdateGeo(geo.Info)
	CloseBrowser()
	Close()
}

type appState struct {
	opMu     sync.Mutex
	uiMu     sync.Mutex
	geoMu    sync.Mutex
	updateMu sync.Mutex

	mu                sync.RWMutex
	browsers          []browser.Browser
	choice            browserChoice
	choiceFile        string
	selectedBrowserID string
	activeBrowsers    []string
	choiceTemporary   bool
	canPick           bool
	basicAvailable    bool
	startInTray       bool
	quitProtection    func(context.Context) bool
	geo               geo.Info
	hasGeo            bool
	lastGeoAttempt    time.Time
	lastGeoSuccess    time.Time
	geoError          string
	fetchGeo          func(context.Context) (geo.Info, error)
	region            regionPolicy
	routeWarning      string
	runningBrowserID  string
	browserProc       *browser.Process
	browserDone       chan struct{}
	launchCancel      context.CancelFunc
	cdpManager        profileSession
	uiCmd             *exec.Cmd
	uiClients         int
	hadUI             bool
	lastUIDisconnect  time.Time
	uiOpenedAt        time.Time
	uiExitedAt        time.Time
	lastError         string
	upd               *updater.Updater
	updateAvailable   string
	updateStatus      string
	updateError       string
}

type stateResponse struct {
	AppVersion        string            `json:"appVersion"`
	TrayAvailable     bool              `json:"trayAvailable"`
	Browsers          []browser.Browser `json:"browsers"`
	SelectedBrowserID string            `json:"selectedBrowserId"`
	AutoBrowser       bool              `json:"autoBrowser"`
	ActiveBrowsers    []string          `json:"activeBrowsers"`
	WebBrowsers       []string          `json:"webBrowsers,omitempty"`
	HasPCPrivacy      bool              `json:"hasPCPrivacy"`
	BasicAvailable    bool              `json:"basicAvailable"`
	SandboxLauncher   bool              `json:"sandboxLauncher"`
	CanPick           bool              `json:"canPick"`
	HasManual         bool              `json:"hasManual"`
	ChoiceTemporary   bool              `json:"choiceTemporary,omitempty"`
	ChoiceMissing     bool              `json:"choiceMissing,omitempty"`
	Geo               *geo.Info         `json:"geo,omitempty"`
	RunningBrowserID  string            `json:"runningBrowserId"`
	GeoUnavailable    bool              `json:"geoUnavailable,omitempty"`
	ManualZone        string            `json:"manualZone,omitempty"`
	RouteWarning      string            `json:"routeWarning,omitempty"`
	LastGeoSuccess    *time.Time        `json:"lastGeoSuccess,omitempty"`
	CDPConnected      bool              `json:"cdpConnected"`
	ActiveSessions    int               `json:"activeSessions"`
	LastError         string            `json:"lastError"`
	UpdateAvailable   string            `json:"updateAvailable,omitempty"`
	UpdateStatus      string            `json:"updateStatus,omitempty"`
	UpdateError       string            `json:"updateError,omitempty"`
}

func (a *appState) snapshot() stateResponse {
	a.mu.RLock()
	defer a.mu.RUnlock()

	resp := stateResponse{
		AppVersion:        appVersion,
		TrayAvailable:     trayAvailable(),
		Browsers:          a.browsers,
		SelectedBrowserID: a.selectedBrowserID,
		AutoBrowser:       a.canPick && !a.choice.Pinned,
		ActiveBrowsers:    append([]string{}, a.activeBrowsers...),
		CanPick:           a.canPick,
		HasPCPrivacy:      hasDesktopPrivacy(),
		BasicAvailable:    a.basicAvailable,
		SandboxLauncher:   sandboxLauncher(),
		HasManual:         a.choice.ManualPath != "",
		ChoiceTemporary:   a.choiceTemporary,
		RunningBrowserID:  a.runningBrowserID,
		ManualZone:        a.region.Zone,
		RouteWarning:      a.routeWarning,
		LastError:         a.lastError,
		UpdateAvailable:   a.updateAvailable,
		UpdateStatus:      a.updateStatus,
		UpdateError:       a.updateError,
	}
	for _, b := range a.browsers {
		if browser.WebSupported(b) {
			resp.WebBrowsers = append(resp.WebBrowsers, b.ID)
		}
	}
	if a.canPick && a.choice.Pinned && !catalogContains(a.browsers, resp.SelectedBrowserID) {
		resp.SelectedBrowserID = ""
		resp.ChoiceMissing = true
	}
	if !a.lastGeoSuccess.IsZero() {
		when := a.lastGeoSuccess
		resp.LastGeoSuccess = &when
	}
	if a.geoError != "" {
		resp.GeoUnavailable = true
		resp.LastError = a.geoError
	}
	if a.hasGeo {
		info := a.geo
		info.IP, info.City = "", ""
		info.Lat, info.Lon = 0, 0
		resp.Geo = &info
	}
	if a.cdpManager != nil {
		resp.CDPConnected = a.cdpManager.Connected()
		resp.ActiveSessions = a.cdpManager.ActiveSessions()
		if resp.LastError == "" {
			if cdpErr := a.cdpManager.LastError(); cdpErr != "" {
				resp.LastError = cdpErr
			}
		}
	}
	return resp
}

func (a *appState) uiConnected() {
	a.mu.Lock()
	panel := a.uiCmd
	a.uiClients++
	a.hadUI = true
	a.uiExitedAt = time.Time{}
	a.mu.Unlock()
	pinPanel(panel)
}

func (a *appState) uiDisconnected() {
	a.mu.Lock()
	if a.uiClients > 0 {
		a.uiClients--
	}
	if a.uiClients == 0 {
		a.lastUIDisconnect = time.Now()
	}
	a.mu.Unlock()
}

func (a *appState) shouldShutdown() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if !a.hadUI || a.uiClients > 0 || a.runningBrowserID != "" || panelWindow(a.uiCmd) != 0 {
		return false
	}
	if !a.lastUIDisconnect.IsZero() && time.Since(a.lastUIDisconnect) >= 3*time.Second {
		return true
	}
	if !a.uiExitedAt.IsZero() && time.Since(a.uiExitedAt) >= 2*time.Second {
		return true
	}
	return false
}

func (a *appState) shouldPollGeo() bool {
	a.mu.RLock()
	running := a.runningBrowserID != "" && a.region.Zone == ""
	last := a.lastGeoAttempt
	a.mu.RUnlock()

	// Do not contact a location service just for opening or focusing the panel.
	return running && (last.IsZero() || time.Since(last) >= geoPollRunningInterval)
}

func (a *appState) openUI(url string) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()

	a.mu.RLock()
	browsers, preferred := a.browsers, a.selectedBrowserID
	current := a.uiCmd
	clients := a.uiClients
	opening := !a.uiOpenedAt.IsZero() && a.lastUIDisconnect.IsZero() && time.Since(a.uiOpenedAt) < 4*time.Second
	a.mu.RUnlock()

	if restoreUI(current, clients, opening) {
		return
	}
	if done := launchNativePanel(url); done != nil {
		a.mu.Lock()
		a.uiCmd = nil
		a.uiOpenedAt = time.Now()
		a.uiExitedAt = time.Time{}
		a.hadUI = true
		a.mu.Unlock()
		go func() {
			<-done
			a.mu.Lock()
			if nativePanelWindow() == 0 && a.uiCmd == nil {
				a.uiExitedAt = time.Now()
			}
			a.mu.Unlock()
		}()
		return
	}
	cmd, err := browser.LaunchUIWindow(browsers, preferred, url)
	if err != nil {
		log.Printf("open UI window: %v", err)
		return
	}
	if cmd == nil {
		return
	}

	a.mu.Lock()
	a.uiCmd = cmd
	a.uiOpenedAt = time.Now()
	a.lastUIDisconnect = time.Time{}
	a.uiExitedAt = time.Time{}
	a.mu.Unlock()

	go func(started *exec.Cmd) {
		_ = started.Wait()
		a.mu.Lock()
		if a.uiCmd == started {
			a.uiCmd = nil
			if a.uiClients == 0 {
				a.uiExitedAt = time.Now()
			}
		}
		a.mu.Unlock()
	}(cmd)
}

func (a *appState) closeUI() {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()

	closeNativePanel()
	a.mu.Lock()
	cmd := a.uiCmd
	a.uiCmd = nil
	a.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// Serialise every provider request with delivery of its result to the browser.
// The Start path must always get its own reading, even after a focus refresh.
func (a *appState) refreshGeo(ctx context.Context, force bool) error {
	a.geoMu.Lock()
	defer a.geoMu.Unlock()
	return a.fetchRegion(ctx, force, regionPolicy{})
}

// Polling and focus events are never permission to start a new IP session.
// Another goroutine may have stopped the profile while we waited for geoMu.
func (a *appState) refreshActive(ctx context.Context) {
	a.geoMu.Lock()
	defer a.geoMu.Unlock()
	a.mu.RLock()
	running := a.runningBrowserID != ""
	mode := a.region
	a.mu.RUnlock()
	if running && mode.Zone == "" {
		_ = a.fetchRegion(ctx, false, mode)
	}
}

func (a *appState) clearPreview() {
	a.geoMu.Lock()
	defer a.geoMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runningBrowserID != "" {
		return
	}
	a.geo = geo.Info{}
	a.hasGeo = false
	a.geoError = ""
	a.routeWarning = ""
	a.lastGeoSuccess = time.Time{}
}

func (a *appState) fetchRegion(ctx context.Context, force bool, mode regionPolicy) error {
	a.mu.Lock()
	session := a.browserDone
	preview := !force && a.runningBrowserID == ""
	if !force && a.hasGeo && a.region == mode && time.Since(a.geo.UpdatedAt) < 2*time.Second {
		a.mu.Unlock()
		return nil
	}
	a.lastGeoAttempt = time.Now()
	a.mu.Unlock()

	info, warning, err := a.lookupRegion(ctx, mode)
	a.mu.Lock()
	if session != a.browserDone {
		a.mu.Unlock()
		return context.Canceled
	}
	mgr := a.cdpManager
	a.routeWarning = warning
	if err != nil {
		// Invalidate the cached location even if the previous reading was recent.
		// Leave an existing browser open, but do not serve the old coordinates.
		a.geoError = "location unavailable"
		a.geo = geo.Info{}
		a.hasGeo = false
		a.mu.Unlock()
		if mgr != nil {
			mgr.UpdateGeo(geo.Info{})
		}
		return err
	}

	// Geo providers return identifying fields that the session does not use.
	info.IP, info.City = "", ""
	if preview {
		// The panel needs only a time zone for a one-off check.
		info.Lat, info.Lon = 0, 0
	}
	changed := !a.hasGeo ||
		a.geo.Timezone != info.Timezone ||
		a.geo.Locale != info.Locale ||
		a.geo.HasCoordinates != info.HasCoordinates ||
		a.geo.Lat != info.Lat ||
		a.geo.Lon != info.Lon
	a.geo = info
	a.hasGeo = true
	a.geoError = ""
	if mode.Zone == "" {
		a.lastGeoSuccess = info.UpdatedAt
	} else {
		a.lastGeoSuccess = time.Time{}
	}
	a.mu.Unlock()

	if changed && mgr != nil {
		mgr.UpdateGeo(info)
	}
	return nil
}

func (a *appState) findBrowser(id string) (browser.Browser, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, b := range a.browsers {
		if id != "" && b.ID == id {
			return b, true
		}
	}
	return browser.Browser{}, false
}

func (a *appState) setError(msg string) {
	a.mu.Lock()
	a.lastError = msg
	a.mu.Unlock()
}

func (a *appState) checkUpdate(ctx context.Context) error {
	a.updateMu.Lock()
	defer a.updateMu.Unlock()

	a.mu.RLock()
	upd := a.upd
	status := a.updateStatus
	a.mu.RUnlock()
	if upd == nil || status != "" {
		return errors.New("unavailable")
	}

	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	tag, available, err := upd.CheckLatest(checkCtx, appVersion)
	if err != nil {
		return err
	}

	a.mu.Lock()
	if a.updateStatus == "" {
		a.updateError = ""
		if available {
			a.updateAvailable = tag
		} else {
			a.updateAvailable = ""
		}
	}
	a.mu.Unlock()
	return nil
}

func (a *appState) startUpdate(ctx context.Context, shutdown context.CancelFunc) error {
	a.mu.Lock()
	upd := a.upd
	if upd == nil {
		a.mu.Unlock()
		return errors.New("обновление недоступно")
	}
	if a.updateStatus != "" {
		a.mu.Unlock()
		return nil
	}
	tag := a.updateAvailable
	if a.runningBrowserID != "" {
		a.mu.Unlock()
		return errors.New("сначала завершите отдельный сеанс")
	}
	if tag == "" || !updater.IsNewer(tag, appVersion) {
		a.mu.Unlock()
		return errors.New("нет доступного обновления")
	}
	a.updateStatus = "updating"
	a.updateError = ""
	a.mu.Unlock()

	go func() {
		updateCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
		defer cancel()

		err := upd.Apply(updateCtx, tag, func() {
			a.stop()
		})
		if err != nil {
			a.mu.Lock()
			a.updateStatus = ""
			a.updateError = err.Error()
			a.mu.Unlock()
			return
		}

		a.mu.Lock()
		a.updateStatus = "restarting"
		a.mu.Unlock()

		time.Sleep(250 * time.Millisecond)
		shutdown()
	}()

	return nil
}

func (a *appState) launch(ctx context.Context, browserID string) error {
	return a.launchRegion(ctx, browserID, regionPolicy{})
}

func (a *appState) launchRegion(ctx context.Context, browserID string, mode regionPolicy) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()

	b, ok := a.findBrowser(browserID)
	if !ok {
		err := errors.New("выбранный браузер не найден")
		a.setError(err.Error())
		return err
	}

	// A duplicate Start must not close the first browser or discard its tabs.
	a.mu.RLock()
	running := a.runningBrowserID
	a.mu.RUnlock()
	if running != "" {
		if running == b.ID {
			return nil
		}
		err := errors.New("Stop the current browser before switching.")
		a.setError(err.Error())
		return err
	}

	if !browser.Available(b) {
		a.rescanLocked()
		err := errors.New("выбранный браузер больше недоступен")
		a.setError(err.Error())
		return err
	}
	mode.browser = b.Path
	a.geoMu.Lock()
	defer a.geoMu.Unlock()
	if err := a.fetchRegion(ctx, true, mode); err != nil {
		return err
	}
	a.mu.RLock()
	info := a.geo
	a.mu.RUnlock()
	if info.Timezone == "" {
		return errors.New("location unavailable")
	}

	cdpPort, err := findFreePort()
	if err != nil {
		err = fmt.Errorf("free port: %w", err)
		a.setError(err.Error())
		return err
	}

	originToken, err := generateSecretHex(16)
	if err != nil {
		err = fmt.Errorf("cdp origin: %w", err)
		a.setError(err.Error())
		return err
	}
	allowedOrigin := fmt.Sprintf("http://%s.invalid", originToken)

	proc, err := browser.LaunchVPN(b, cdpPort, allowedOrigin, info.Timezone, info.Locale)
	if err != nil {
		a.setError(err.Error())
		return err
	}

	// A browser picked from the frontmost window must not become a permanent
	// preference or overwrite the user's fallback browser on disk.
	a.mu.RLock()
	choice, temporary, auto := a.choice, a.choiceTemporary, a.canPick && !a.choice.Pinned
	a.mu.RUnlock()
	if !auto && (choice.ID != b.ID || temporary) {
		choice.ID = b.ID
		temporary = choice.save(a.choiceFile) != nil
	}
	launchCtx, launchCancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})

	a.mu.Lock()
	a.browserProc = proc
	a.browserDone = doneCh
	a.launchCancel = launchCancel
	a.runningBrowserID = b.ID
	a.region = mode
	a.selectedBrowserID = b.ID
	a.choice, a.choiceTemporary = choice, temporary
	a.lastError = ""
	a.mu.Unlock()

	go func(started *browser.Process, id string, done chan struct{}, cancelFn context.CancelFunc) {
		_ = started.Wait()
		close(done)
		cancelFn()

		a.mu.Lock()
		if a.browserProc == started {
			// A browser can exit cleanly before its endpoint is ready (for
			// instance when a portable build requires its own installer).
			if a.cdpManager == nil && a.lastError == "" {
				a.lastError = "browserClosedBeforeReady"
			}
			a.geo = geo.Info{}
			a.region = regionPolicy{}
			a.routeWarning = ""
			a.hasGeo = false
			a.geoError = ""
			if a.cdpManager != nil {
				a.cdpManager.Close()
				a.cdpManager = nil
			}
			a.browserProc = nil
			a.browserDone = nil
			a.launchCancel = nil
			if a.runningBrowserID == id {
				a.runningBrowserID = ""
				a.lastGeoSuccess = time.Time{}
			}
		}
		a.mu.Unlock()
	}(proc, b.ID, doneCh, launchCancel)

	go func(lctx context.Context, port int, origin string, started *browser.Process, initial geo.Info) {
		var mgr profileSession
		var err error
		if b.Firefox() {
			mgr, err = cdp.ConnectFirefox(lctx, port, initial)
		} else {
			mgr, err = cdp.Connect(lctx, port, origin, initial)
		}
		if err != nil {
			if lctx.Err() != nil {
				return
			}
			a.mu.Lock()
			if a.browserProc == started {
				a.lastError = fmt.Sprintf("%s: %v", b.Name, err)
			}
			a.mu.Unlock()
			return
		}

		// A refresh can finish while the connection is opening. Publish the
		// manager and catch up to that result before the next refresh.
		a.geoMu.Lock()
		defer a.geoMu.Unlock()
		a.mu.Lock()
		if a.browserProc != started {
			a.mu.Unlock()
			mgr.Close()
			return
		}
		a.cdpManager = mgr
		latest := a.geo
		a.mu.Unlock()

		if latest != initial {
			mgr.UpdateGeo(latest)
		}
	}(launchCtx, cdpPort, allowedOrigin, proc, info)

	return nil
}

func (a *appState) stop() {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	a.stopLocked()
}

func (a *appState) stopLocked() {
	a.mu.Lock()
	mgr := a.cdpManager
	proc := a.browserProc
	doneCh := a.browserDone
	cancelFn := a.launchCancel
	a.cdpManager = nil
	a.browserProc = nil
	a.browserDone = nil
	a.launchCancel = nil
	a.runningBrowserID = ""
	a.region = regionPolicy{}
	a.routeWarning = ""
	a.lastGeoSuccess = time.Time{}
	a.geo = geo.Info{}
	a.hasGeo = false
	a.geoError = ""
	a.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	if mgr != nil {
		mgr.CloseBrowser()
	}

	if doneCh != nil {
		select {
		case <-doneCh:
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}

	if proc != nil {
		if proc.Terminate() && doneCh != nil {
			select {
			case <-doneCh:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
		_ = proc.Kill()
	}
}

func findFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func generateSecretHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func tokenMatches(provided, expected string) bool {
	if len(provided) != len(expected) || expected == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func withSecurityMiddleware(next http.Handler, expectedHost, expectedOrigin, apiToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != expectedHost {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'; object-src 'none'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), usb=(), display-capture=(), payment=(), serial=(), accelerometer=(), gyroscope=(), browsing-topics=()")
		w.Header().Set("Cache-Control", "no-store")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			if origin := r.Header.Get("Origin"); origin != "" && origin != expectedOrigin {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			tok := r.Header.Get("X-App-Token")
			if tok == "" && r.URL.Path == "/api/events" {
				tok = r.URL.Query().Get("token")
			}
			if !tokenMatches(tok, apiToken) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func main() {
	configurePlatform()
	if firefoxNativeEntry(os.Args[1:]) {
		return
	}
	runtime.LockOSThread()
	if len(os.Args) > 1 && os.Args[1] == "--tracking-filter" {
		os.Exit(applyShieldCommand(os.Args[2:]))
	}

	noUI := flag.Bool("no-ui", false, "run HTTP API without opening the app window")
	startInTray := flag.Bool("tray", false, "start in the notification area or menu bar")
	port := flag.Int("port", 0, "local HTTP port (0 for random free port)")
	after := flag.Int("after-update", 0, "wait for the previous Shifrus instance to exit")
	flag.BoolVar(&smokeUI, "smoke", false, "verify the desktop panel without applying protection")
	flag.Parse()
	if smokeUI {
		if err := validatePanelSmoke(); err != nil {
			log.Fatal(err)
		}
	}
	if smokeUI && (!hasDesktopPrivacy() || *noUI || *startInTray) {
		log.Fatal("smoke requires the native desktop panel")
	}
	// Do not hand activation back to the instance that just installed us.
	if runtime.GOOS == "windows" && *after > 0 && *after != os.Getpid() {
		if previous, err := os.FindProcess(*after); err == nil {
			done := make(chan struct{})
			go func() { _, _ = previous.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(12 * time.Second):
			}
		}
	}

	if !*noUI {
		release, err := claimUI()
		if err != nil {
			log.Fatal(err)
		}
		if release == nil {
			return
		}
		defer release()
	}

	apiToken, err := generateSecretHex(32)
	if err != nil {
		log.Fatalf("generate api token: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	upd, err := updater.Default()
	if err != nil {
		log.Printf("updater disabled: %v", err)
	}

	state := &appState{
		upd:            upd,
		basicAvailable: hasDesktopPrivacy() && !*noUI,
		startInTray:    hasDesktopPrivacy() && *startInTray && !*noUI,
	}
	state.initBrowsers(filepath.Join(browser.DataDir(), "browser-choice.json"), !*noUI)

	// GitHub is contacted only on request, never just for opening the panel.
	go func() {
		// A forced start can land between ticks. Limit polling to active profiles.
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if state.shouldPollGeo() {
					state.refreshActive(ctx)
				}
			}
		}
	}()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}
	expectedHost := ln.Addr().String()
	actualURL := fmt.Sprintf("http://%s", expectedHost)

	rawIndex, err := fs.ReadFile(web.Assets, "index.html")
	if err != nil {
		log.Fatalf("read embedded index.html: %v", err)
	}
	rawIndex = bytes.ReplaceAll(rawIndex, []byte("__PLATFORM__"), []byte(runtime.GOOS))
	renderedIndex := bytes.ReplaceAll(rawIndex, []byte("__APP_TOKEN__"), []byte(apiToken))

	mux := http.NewServeMux()
	if smokeUI {
		renderedIndex = addPanelSmokeProbe(mux, renderedIndex)
	}
	mux.HandleFunc("/api/local", state.serveLocal)
	if hasDesktopPrivacy() {
		mux.HandleFunc("/api/privacy/", servePCPrivacy)
		if !*noUI {
			mux.HandleFunc("/api/privacy/claude", state.serveWeb)
			if runtime.GOOS == "windows" {
				mux.Handle("/api/privacy/offline", &offlineFolder{})
			}
			defer registerPrivacyTools(ctx, mux, state)()
		}
	}
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot())
	})

	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		state.uiConnected()
		defer state.uiDisconnected()

		if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
			return
		}
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})

	mux.HandleFunc("/api/browsers", state.serveBrowserChoice)
	mux.HandleFunc("/api/browser-icon", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		b, ok := state.findBrowser(r.URL.Query().Get("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		// JSON encoding handles the small PNG as base64. No paths leave the app.
		writeJSON(w, http.StatusOK, browser.IconPNG(b))
	})
	mux.HandleFunc("/api/extension", exportExtension)
	mux.HandleFunc("/api/open-ui", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !*noUI {
			state.openUI(actualURL)
		}
		writeJSON(w, http.StatusOK, state.snapshot())
	})

	mux.HandleFunc("/api/routes", state.regionHandler(ctx, "routes"))
	mux.HandleFunc("/api/preview", state.regionHandler(ctx, "preview"))
	mux.HandleFunc("/api/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		state.refreshActive(ctx)
		writeJSON(w, http.StatusOK, state.snapshot())
	})

	mux.HandleFunc("/api/launch", state.regionHandler(ctx, "launch"))

	mux.HandleFunc("/api/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		state.stop()
		writeJSON(w, http.StatusOK, state.snapshot())
	})

	mux.HandleFunc("/api/update/check", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		if err := state.checkUpdate(r.Context()); err != nil {
			http.Error(w, "unavailable", 502)
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot())
	})
	mux.HandleFunc("/api/update", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := state.startUpdate(ctx, cancel); err != nil {
			state.mu.Lock()
			state.updateError = err.Error()
			state.mu.Unlock()
			writeJSON(w, http.StatusBadRequest, state.snapshot())
			return
		}
		writeJSON(w, http.StatusOK, state.snapshot())
	})

	staticFS, err := fs.Sub(web.Assets, ".")
	if err != nil {
		log.Fatalf("embedded assets: %v", err)
	}
	fileServer := http.FileServer(http.FS(staticFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(renderedIndex)
			return
		}
		fileServer.ServeHTTP(w, r)
	})

	log.Printf("Shifrus listening on %s", actualURL)

	srv := &http.Server{
		Handler:           withSecurityMiddleware(mux, expectedHost, actualURL, apiToken),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http serve: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	if !*noUI {
		runUI(ctx, cancel, state, actualURL, apiToken)
	} else {
		<-ctx.Done()
	}

	state.closeUI()
	state.stop()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}
