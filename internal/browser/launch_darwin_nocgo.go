//go:build darwin && !cgo

package browser

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func readMacInfo(path string) (macInfo, error) {
	var info macInfo
	for key, out := range map[string]*string{"CFBundleExecutable": &info.executable, "CFBundleIdentifier": &info.identifier, "CFBundlePackageType": &info.packageType} {
		data, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-expect", "string", "-o", "-", "--", path).Output()
		if err != nil {
			return macInfo{}, err
		}
		*out = strings.TrimSuffix(string(data), "\n")
	}
	return info, nil
}

// A build without CoreFoundation cannot attest to managed preferences.
func macPolicy(string) error        { return ErrPrivateUnsupported }
func checkDataPolicy(Browser) error { return nil }

func startBrowserProcess(b Browser, args []string, tz string) (*Process, error) {
	bundle := appBundlePath(b.Path)
	if bundle == "" || !verifyMacBrowser(b, applicationRoots(), readMacInfo) {
		return nil, os.ErrInvalid
	}

	openArgs := []string{"-n", "-W", "-a", bundle}
	if tz != "" {
		openArgs = append(openArgs, "--env", "TZ="+tz)
	}
	openArgs = append(openArgs, "--args")
	openArgs = append(openArgs, args...)

	cmd := exec.Command("/usr/bin/open", openArgs...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", b.Name, err)
	}
	return newCmdProcess(cmd), nil
}
