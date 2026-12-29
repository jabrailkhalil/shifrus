package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirefoxDistributionPolicyInPrivateMode(t *testing.T) {
	dir := t.TempDir()
	b := Browser{ID: "manual-esr", Family: "firefox-esr", Path: filepath.Join(dir, "firefox.exe")}
	if err := checkPrivateInstall(b); err != nil {
		t.Fatal(err)
	}
	distribution := filepath.Join(dir, "distribution")
	if err := os.Mkdir(distribution, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distribution, "policies.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkPrivateInstall(b); err != ErrPrivateUnsupported {
		t.Fatal(err)
	}
}
