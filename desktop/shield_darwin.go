package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func systemHosts() string { return "/private/etc/hosts" }

func openHosts(path string) (*os.File, []byte, error) { return accessHosts(path, false) }

// Open the canonical entry without following aliases. The editing lock is
// advisory on Darwin, so re-check identity and the exact bytes before writing.
func accessHosts(path string, editing bool) (*os.File, []byte, error) {
	flags, lock := os.O_RDONLY, syscall.LOCK_SH
	if editing {
		flags, lock = os.O_RDWR, syscall.LOCK_EX
	}
	f, err := os.OpenFile(path, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, errDenied
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 ||
		(path == systemHosts() && (info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0)) {
		f.Close()
		return nil, nil, errDenied
	}
	if syscall.Flock(int(f.Fd()), lock|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, nil, errConflict
	}
	data, err := io.ReadAll(io.LimitReader(f, shieldMax+1))
	if err != nil || len(data) > shieldMax {
		f.Close()
		return nil, nil, errFormat
	}
	return f, data, nil
}

// No password handling, untrusted path, shell fragment or hostname crosses the
// approval dialog. Only the installed bundle's fixed, non-UI subcommand runs.
const authorizeFilter = `on run args
    set tool to quoted form of (item 1 of args)
    set rev to quoted form of (item 2 of args)
    set mask to quoted form of (item 3 of args)
    try
        do shell script tool & " --tracking-filter " & rev & " " & mask with administrator privileges with prompt "Shifrus needs permission to update its tracker block in /etc/hosts."
        return "0"
    on error errText number errCode
        if errCode is -128 then return "cancelled"
        return (errCode as text)
    end try
end run`

func requestSystemShield(revision, mask string) error {
	if !validShieldCommand([]string{revision, mask}) {
		return errChoice
	}
	if os.Geteuid() == 0 {
		return rewriteHosts(systemHosts(), revision, mask)
	}
	path, err := os.Executable()
	if err != nil || !filepath.IsAbs(path) || !strings.HasSuffix(path, "/Shifrus.app/Contents/MacOS/shifrus") {
		return errDenied
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return errDenied
	}
	out, err := exec.Command("/usr/bin/osascript", "-e", authorizeFilter, real, revision, mask).Output()
	if err != nil || bytes.Equal(bytes.TrimSpace(out), []byte("cancelled")) {
		return errElevation
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || code < 0 || code >= len(shieldExit) {
		return errVerification
	}
	return shieldExit[code]
}
