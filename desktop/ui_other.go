//go:build !darwin || !cgo

package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"shifrus/internal/browser"
)

type instanceInfo struct {
	URL   string `json:"url"`
	Token string `json:"activation"`
}

func instanceFilePath() string {
	return filepath.Join(browser.DataDir(), "instance.json")
}

func isValidLocalInstanceURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return false
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return false
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port >= 1 && port <= 65535
}

func writeInstanceFile(rawURL, token string) error {
	path := instanceFilePath()
	data, err := json.Marshal(instanceInfo{URL: rawURL, Token: token})
	if err != nil {
		return err
	}
	return writePrivateFile(path, data)
}

func preflightUI() bool {
	data, err := readPrivateFile(instanceFilePath(), 4096)
	if err != nil {
		return false
	}
	var inst instanceInfo
	if err := json.Unmarshal(data, &inst); err != nil || !isValidLocalInstanceURL(inst.URL) || inst.Token == "" {
		return false
	}

	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	reopenClient := &http.Client{Timeout: 2 * time.Second, CheckRedirect: noRedirect}
	reopenReq, err := http.NewRequest(http.MethodPost, inst.URL+"/api/open-ui", nil)
	if err != nil {
		return false
	}
	reopenReq.Header.Set("Content-Type", "application/json")
	reopenReq.Header.Set("X-App-Token", inst.Token)
	reopenResp, err := reopenClient.Do(reopenReq)
	if err != nil {
		return false
	}
	reopenResp.Body.Close()
	return reopenResp.StatusCode == http.StatusNoContent
}

func runUI(ctx context.Context, cancel context.CancelFunc, state *appState, url, token string) {
	if smokeUI {
		if err := runPanelSmoke(ctx, url, state.panel); err != nil {
			log.Fatalf("Windows smoke: %v", err)
		}
		cancel()
		return
	}
	if err := writeInstanceFile(url, token); err == nil {
		defer os.Remove(instanceFilePath())
	} else {
		log.Print("could not save window activation address")
	}

	// Keep the shell's menu message loop free during a Windows prompt.
	quit := make(chan struct{}, 1)
	stopTray := startTray(func() { state.openUI(url) }, func() {
		select {
		case quit <- struct{}{}:
		default:
		}
	})
	defer stopTray()
	// No WebView until the first click. If Explorer cannot host the
	// notification icon, keep a visible way to control and close the app.
	// A user login can start the app before Explorer publishes its tray.
	// Allow one tray refresh cycle before falling back to a visible window.
	waitForClick := state.startInTray
	trayDeadline := time.Now().Add(3 * time.Second)
	if !waitForClick {
		state.openUI(url)
	}
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	finish := func() bool {
		if state.quitProtection != nil && !state.quitProtection(ctx) {
			state.openUI(url)
			return false
		}
		cancel()
		return true
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-quit:
			if finish() {
				return
			}
			select {
			case <-quit:
			default:
			}
		case <-ticker.C:
			state.mu.RLock()
			panel := state.uiCmd
			waitForClick = waitForClick && !state.hadUI
			state.mu.RUnlock()
			if waitForClick && !trayAvailable() && !time.Now().Before(trayDeadline) {
				waitForClick = false
				state.openUI(url)
			}
			pinPanel(panel)
			if state.shouldShutdown() && finish() {
				return
			}
		}
	}
}
