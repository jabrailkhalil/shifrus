//go:build windows

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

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
		err = privatePolicy(key, name)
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
	if err == nil && (typ != syscall.REG_DWORD || size != 4 || mode == 1) {
		return ErrPrivateDisabled
	}
	// Policy has priority over profile defaults. Do not silently relax the
	// requested mode and do not read any managed URLs or domain names.
	lists := []string{"CookiesAllowedForUrls", "CookiesSessionOnlyForUrls"}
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
