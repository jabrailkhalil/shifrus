package browser

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

type Browser struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"-"`
	Family string `json:"family,omitempty"`
	Custom bool   `json:"custom,omitempty"`
}

func (b Browser) Firefox() bool {
	return b.ID == "firefox" || b.ID == "firefox-esr" || b.Family == "firefox" || b.Family == "firefox-esr"
}

// Process represents a launched browser instance regardless of whether it was
// started directly or via macOS LaunchServices.
type Process struct {
	waitFn      func() error
	terminateFn func() bool
	killFn      func() error
}

func (p *Process) Wait() error {
	if p == nil || p.waitFn == nil {
		return nil
	}
	return p.waitFn()
}

func (p *Process) Terminate() bool {
	if p == nil || p.terminateFn == nil {
		return false
	}
	return p.terminateFn()
}

func (p *Process) Kill() error {
	if p == nil || p.killFn == nil {
		return nil
	}
	return p.killFn()
}

func newCmdProcess(cmd *exec.Cmd) *Process {
	return &Process{
		waitFn: cmd.Wait,
		terminateFn: func() bool {
			if runtime.GOOS == "windows" || cmd.Process == nil {
				return false
			}
			return cmd.Process.Signal(syscall.SIGTERM) == nil
		},
		killFn: func() error {
			if cmd.Process == nil {
				return nil
			}
			return cmd.Process.Kill()
		},
	}
}

func startDirectProcess(b Browser, args []string, tz string) (*Process, error) {
	cmd := exec.Command(b.Path, args...)
	if runtime.GOOS != "windows" && tz != "" {
		cmd.Env = replaceEnv(os.Environ(), "TZ", tz)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", b.Name, err)
	}
	return newCmdProcess(cmd), nil
}

func DataDir() string {
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		return filepath.Join(base, "shifrus")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".shifrus")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("shifrus-%d", os.Getuid()))
}

// LaunchLocal starts an independent, ordinary profile. No remote control,
// IP location service or changes to the user's existing browser profile.
func LaunchLocal(b Browser) (*Process, error) {
	return launchLocalIn(b, DataDir(), startBrowserProcess)
}

func launchLocalIn(b Browser, base string, start func(Browser, []string, string) (*Process, error)) (*Process, error) {
	if !validProfileID(b.ID) {
		return nil, os.ErrInvalid
	}
	if err := checkDataPolicy(b); err != nil {
		return nil, err
	}
	dir := filepath.Join(base, "local-profiles", b.ID)
	if err := prepareProfile(dir, b.Firefox()); err != nil {
		return nil, err
	}
	if b.Firefox() {
		if err := prepareFirefox(dir); err != nil {
			return nil, err
		}
		return start(b, []string{"-no-remote", "-profile", dir, "about:blank"}, "")
	}
	if err := markFirstRunDone(dir); err != nil {
		return nil, err
	}
	return start(b, []string{"--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check", "--disable-fre", "about:blank"}, "")
}

func LaunchVPN(b Browser, cdpPort int, allowedOrigin, tz, locale string) (*Process, error) {
	if !validProfileID(b.ID) {
		return nil, os.ErrInvalid
	}
	if err := checkDataPolicy(b); err != nil {
		return nil, err
	}
	profileDir := filepath.Join(DataDir(), "profiles", b.ID)
	if err := prepareProfile(profileDir, b.Firefox()); err != nil {
		return nil, fmt.Errorf("create profile dir: %w", err)
	}
	if b.Firefox() {
		if err := prepareFirefox(profileDir); err != nil {
			return nil, err
		}
		// Target a new instance and profile. Never attach to a user's open session.
		args := []string{"-no-remote", "-profile", profileDir, "--remote-debugging-port", fmt.Sprint(cdpPort), "about:blank"}
		return startBrowserProcess(b, args, "")
	}
	if err := markFirstRunDone(profileDir); err != nil {
		return nil, err
	}

	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", cdpPort),
		fmt.Sprintf("--user-data-dir=%s", profileDir),
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-fre",
	}
	if allowedOrigin != "" {
		args = append(args, fmt.Sprintf("--remote-allow-origins=%s", allowedOrigin))
	}
	if locale != "" {
		args = append(args, fmt.Sprintf("--lang=%s", locale))
	}

	return startBrowserProcess(b, args, tz)
}

// Auto-open the service window only with installed hosts. A custom EXE
// always needs a separate user action. Keep the public list order stable.
func panelHosts(browsers []Browser, preferred string) []Browser {
	for i, b := range browsers {
		if !b.Custom && !b.Firefox() && b.ID == preferred && i > 0 {
			hosts := append([]Browser{b}, browsers[:i]...)
			return append(hosts, browsers[i+1:]...)
		}
	}
	return browsers
}

func LaunchUIWindow(browsers []Browser, preferred, url string) (*exec.Cmd, error) {
	for _, host := range panelHosts(browsers, preferred) {
		if host.Custom || host.Firefox() || !validProfileID(host.ID) || !Available(host) || checkDataPolicy(host) != nil {
			continue
		}
		uiProfile := filepath.Join(DataDir(), "ui-profile-"+host.ID)
		if prepareProfile(uiProfile, false) != nil || markFirstRunDone(uiProfile) != nil {
			continue
		}
		args := []string{
			fmt.Sprintf("--app=%s", url),
			"--window-size=380,460",
			fmt.Sprintf("--user-data-dir=%s", uiProfile),
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-fre",
			"--disable-features=Translate",
			"--disable-background-networking",
			"--disable-sync",
			"--no-pings",
		}
		cmd := exec.Command(host.Path, args...)
		if err := cmd.Start(); err == nil {
			return cmd, nil
		}
	}

	// Firefox does not support Chromium's --app. Prefer a scoped panel
	// to opening the loopback address in a user's regular browsing profile.
	for _, host := range browsers {
		if host.Custom || !host.Firefox() || !validProfileID(host.ID) || !Available(host) {
			continue
		}
		dir := filepath.Join(DataDir(), "ui-profile-"+host.ID)
		if prepareProfile(dir, true) != nil || prepareFirefox(dir) != nil {
			continue
		}
		cmd := exec.Command(host.Path, "-no-remote", "-profile", dir, "-width", "430", "-height", "590", "-new-window", url)
		if cmd.Start() == nil {
			return cmd, nil
		}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		// Never fall back to the ordinary browser profile on an isolation error.
		return nil, fmt.Errorf("no isolated browser available for panel")
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func replaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

// Check the selected file without ever searching PATH for a missing program.
func Available(b Browser) bool {
	if !filepath.IsAbs(b.Path) {
		return false
	}
	stat, err := os.Stat(b.Path)
	if err != nil || !stat.Mode().IsRegular() || (runtime.GOOS != "windows" && stat.Mode().Perm()&0111 == 0) {
		return false
	}
	if b.Custom {
		checked, err := Manual(b.Path)
		return err == nil && checked.ID == b.ID
	}
	return platformAvailable(b)
}

func SameFile(a, b Browser) bool {
	left, err := os.Stat(a.Path)
	if err != nil {
		return false
	}
	right, err := os.Stat(b.Path)
	return err == nil && os.SameFile(left, right)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
