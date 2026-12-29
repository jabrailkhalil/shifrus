//go:build darwin

package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMacBundleXMLAndBinaryPropertyLists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(os.Getenv("HOME"), "Applications")
	plist, exe := mockMacBrowser(t, root, "Google Chrome", "Google Chrome")
	data := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>Google Chrome</string>
<key>CFBundleIdentifier</key><string>com.google.Chrome</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>`
	if err := os.WriteFile(plist, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"xml1", "binary1"} {
		if result, err := exec.Command("/usr/bin/plutil", "-convert", format, "--", plist).CombinedOutput(); err != nil {
			t.Fatalf("plist: %s %v", result, err)
		}
		list := detectMac([]string{root}, readMacInfo)
		if len(list) != 1 || list[0].Path != exe || !Available(list[0]) {
			t.Fatalf("could not detect %s: %v", format, list)
		}
	}
	if err := os.WriteFile(plist, []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if Available(Browser{ID: "chrome", Path: exe}) {
		t.Fatal("cached stale Info.plist")
	}
}

func TestMacPrivateLocksAndPolicy(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "SingletonLock")
	if err := os.Symlink("dangling-lock-1234", lock); err != nil {
		t.Fatal(err)
	}
	if err := macProfileIdle("chrome", dir); err != ErrPrivateBusy {
		t.Fatal("ignored Chromium lock", err)
	}
	if _, err := os.Lstat(lock); err != nil {
		t.Fatal("lock was removed", err)
	}
	file := filepath.Join(dir, ".parentlock")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := macProfileIdle("firefox", dir); err != nil {
		t.Fatal("unlocked .parentlock", err)
	}
	alias := filepath.Join(dir, "shared")
	if err := os.Link(file, alias); err != nil {
		t.Fatal(err)
	}
	if err := macProfileIdle("firefox", dir); err != ErrPrivateBusy {
		t.Fatal("accepted hardlinked lock", err)
	}
	_, exe := mockMacBrowser(t, dir, "Firefox", "firefox")
	b := Browser{ID: "firefox", Path: exe}
	policy := filepath.Join(dir, "Firefox.app", "Contents", "Resources", "distribution", "policies.json")
	if err := checkPrivateInstall(b); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(policy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policy, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkPrivateInstall(b); err != ErrPrivateUnsupported {
		t.Fatal("ignored Firefox distribution policies", err)
	}
}

func TestMacLaunchRejectsUnknownApp(t *testing.T) {
	missing := Browser{ID: "chrome", Path: filepath.Join(t.TempDir(), "fake.app", "Contents", "MacOS", "invalid")}
	if _, err := startBrowserProcess(missing, []string{"about:blank"}, ""); err == nil {
		t.Fatal("unknown application accepted")
	}
}
