//go:build windows

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Do not let a managed UserDataDir redirect an isolated launch to the
// regular profile. Check only for presence, never read the configured path.
func checkDataPolicy(b Browser) error {
	family := b.Family
	if family == "" {
		family = b.ID
	}
	var path string
	switch family {
	case "chrome":
		path = `Google\Chrome`
	case "edge":
		path = `Microsoft\Edge`
	case "chromium":
		path = "Chromium"
	default:
		return nil
	}
	return checkPolicyKeys(path, func(key syscall.Handle) error {
		name, _ := syscall.UTF16PtrFromString("UserDataDir")
		if syscall.RegQueryValueEx(key, name, nil, nil, nil, nil) != syscall.ERROR_FILE_NOT_FOUND {
			return ErrPrivateUnsupported
		}
		return nil
	})
}

func checkPrivateInstall(b Browser) error {
	if b.Firefox() {
		path := filepath.Join(filepath.Dir(b.Path), "distribution", "policies.json")
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return ErrPrivateUnsupported
		}
	}
	return nil
}

// A browser may silently ignore a private-window switch if its administrator
// has disabled it. Respect these local policies. Never try to override them.
func checkPrivate(family, dir string) error {
	var path, name string
	switch family {
	case "firefox", "firefox-esr":
		path, name = "Mozilla\\Firefox", "DisablePrivateBrowsing"
		// With -no-remote Firefox will reject a second process using the
		// same profile. A stale, unlocked file is safe to leave to Firefox.
		f, err := os.Open(filepath.Join(dir, "parent.lock"))
		if err == nil {
			_ = f.Close()
		} else if errors.Is(err, syscall.Errno(32)) { // ERROR_SHARING_VIOLATION
			return ErrPrivateBusy
		} else if !os.IsNotExist(err) {
			return err
		}
	case "chrome":
		path, name = "Google\\Chrome", "IncognitoModeAvailability"
	case "edge":
		path, name = "Microsoft\\Edge", "InPrivateModeAvailability"
	default:
		return nil
	}
	return checkPolicyKeys(path, func(key syscall.Handle) error { return privatePolicy(key, name) })
}

func checkPolicyKeys(path string, check func(syscall.Handle) error) error {
	subkey, _ := syscall.UTF16PtrFromString("SOFTWARE\\Policies\\" + path)
	for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		var key syscall.Handle
		err := syscall.RegOpenKeyEx(root, subkey, 0, syscall.KEY_QUERY_VALUE, &key)
		if err == syscall.ERROR_FILE_NOT_FOUND {
			continue
		}
		if err != nil {
			return err
		}
		err = check(key)
		syscall.RegCloseKey(key)
		if err != nil {
			return err
		}
	}
	return nil
}

func privatePolicy(key syscall.Handle, name string) error {
	value, _ := syscall.UTF16PtrFromString(name)
	var typ, mode uint32
	size := uint32(unsafe.Sizeof(mode))
	err := syscall.RegQueryValueEx(key, value, nil, &typ, (*byte)(unsafe.Pointer(&mode)), &size)
	if err != nil && err != syscall.ERROR_FILE_NOT_FOUND {
		return err
	}
	if err == nil && (typ != syscall.REG_DWORD || size != 4 || mode != 0 && (name == "DisablePrivateBrowsing" || mode != 2)) {
		return ErrPrivateDisabled
	}
	// Policy has priority over profile defaults. Do not silently relax the
	// requested mode and do not read any managed URLs or domain names.
	lists := []string{"CookiesAllowedForUrls", "CookiesSessionOnlyForUrls", "ThirdPartyCookiesAllowedForUrls", "GeolocationAllowedForUrls"}
	if name == "DisablePrivateBrowsing" {
		lists = []string{"Cookies", "Preferences\\network.cookie.cookieBehavior", "Preferences\\network.cookie.cookieBehavior.pbmode"}
	} else {
		for _, policy := range []string{"DefaultCookiesSetting", "BlockThirdPartyCookies", "UserDataDir"} {
			kn, _ := syscall.UTF16PtrFromString(policy)
			if syscall.RegQueryValueEx(key, kn, nil, nil, nil, nil) != syscall.ERROR_FILE_NOT_FOUND {
				return ErrPrivateUnsupported
			}
		}
	}
	for _, list := range lists {
		sub, _ := syscall.UTF16PtrFromString(list)
		var child syscall.Handle
		err := syscall.RegOpenKeyEx(key, sub, 0, syscall.KEY_QUERY_VALUE, &child)
		if err == nil {
			syscall.RegCloseKey(child)
			return ErrPrivateUnsupported
		}
		if err != syscall.ERROR_FILE_NOT_FOUND {
			return err
		}
	}
	return nil
}
