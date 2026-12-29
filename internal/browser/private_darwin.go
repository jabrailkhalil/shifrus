//go:build darwin

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func trustedProfileDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || st.Uid != uint32(os.Getuid()) || info.Mode().Perm()&0022 != 0 {
		return os.ErrPermission
	}
	return nil
}

func trustedProfileFile(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1 && st.Uid == uint32(os.Getuid()) && info.Mode().Perm()&0022 == 0
}

func checkPrivate(family, dir string) error {
	if err := macPolicy(family); err != nil {
		return err
	}
	return macProfileIdle(family, dir)
}

// Never remove lock files or signal an existing browser. Chromium's
// SingletonLock and Firefox's legacy lock can be intentionally dangling links.
func macProfileIdle(family, dir string) error {
	firefox := family == "firefox" || family == "firefox-esr"
	name := "SingletonLock"
	if firefox {
		name = "lock"
	}
	if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
		return ErrPrivateBusy
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !firefox {
		return nil
	}
	lock := filepath.Join(dir, ".parentlock")
	if err := validProfileFile(lock); err != nil {
		return ErrPrivateBusy
	}
	f, err := os.Open(lock)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	// A previous Firefox can leave an unlocked .parentlock. Query the
	// advisory lock without acquiring, modifying or deleting that file.
	state := syscall.Flock_t{Type: syscall.F_WRLCK}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &state); err != nil {
		return err
	}
	if state.Type != syscall.F_UNLCK {
		return ErrPrivateBusy
	}
	return nil
}

// Firefox distribution policies can override the isolated user.js. Treat
// their presence as a reason to decline a guaranteed cookie mode.
func checkPrivateInstall(b Browser) error {
	if !b.Firefox() {
		return nil
	}
	path := filepath.Join(appBundlePath(b.Path), "Contents", "Resources", "distribution", "policies.json")
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return ErrPrivateUnsupported
	}
	return nil
}
