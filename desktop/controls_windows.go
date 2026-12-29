package main

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"shifrus/internal/browser"
)

type registrySettings struct{}

var (
	registryLib         = browser.SystemDLL("advapi32.dll")
	setRegistryValue    = registryLib.NewProc("RegSetValueExW")
	deleteRegistryValue = registryLib.NewProc("RegDeleteValueW")
)

func newControls() *controls {
	dir, err := os.UserCacheDir()
	var file string
	if err == nil && filepath.IsAbs(dir) {
		file = filepath.Join(dir, "Shifrus", "privacy-undo.json")
	}
	return &controls{store: registrySettings{}, historyFile: file}
}

func openPreference(root syscall.Handle, path string, access uint32) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var key syscall.Handle
	if err = syscall.RegOpenKeyEx(root, name, 0, access, &key); err != nil {
		return 0, err
	}
	return key, nil
}

func readDWORD(key syscall.Handle, name string) (int, error) {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var data [4]byte
	length := uint32(len(data))
	var kind uint32
	err = syscall.RegQueryValueEx(key, n, nil, &kind, &data[0], &length)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return absentValue, nil
	}
	if err != nil {
		return 0, err
	}
	if kind != syscall.REG_DWORD || length != 4 || binary.LittleEndian.Uint32(data[:]) > 1 {
		return 0, os.ErrInvalid
	}
	return int(data[0]), nil
}
func (registrySettings) managed(s settingSpec) (bool, error) {
	if s.policyPath == "" {
		return false, nil
	}
	for _, root := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		key, err := openPreference(root, s.policyPath, syscall.KEY_QUERY_VALUE|syscall.KEY_WOW64_64KEY)
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
			continue
		}
		if err != nil {
			return false, err
		}
		v, err := readDWORD(key, s.policyName)
		syscall.RegCloseKey(key)
		if err != nil {
			return false, err
		}
		if v != absentValue {
			return true, nil
		}
	}
	return false, nil
}
func (registrySettings) read(s settingSpec) (int, error) {
	key, err := openPreference(syscall.HKEY_CURRENT_USER, s.path, syscall.KEY_QUERY_VALUE)
	if err != nil {
		return 0, err
	}
	defer syscall.RegCloseKey(key)
	return readDWORD(key, s.name)
}
func (registrySettings) replace(s settingSpec, from, to int) error {
	if to < absentValue || to > 1 {
		return os.ErrInvalid
	}
	key, err := openPreference(syscall.HKEY_CURRENT_USER, s.path, syscall.KEY_QUERY_VALUE|syscall.KEY_SET_VALUE)
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	current, err := readDWORD(key, s.name)
	if err != nil {
		return err
	}
	if current != from {
		return errMismatch
	}
	n, err := syscall.UTF16PtrFromString(s.name)
	if err != nil {
		return err
	}
	var code uintptr
	if to == absentValue {
		code, _, _ = deleteRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(n)))
	} else {
		value := uint32(to)
		code, _, _ = setRegistryValue.Call(uintptr(key), uintptr(unsafe.Pointer(n)), 0, syscall.REG_DWORD, uintptr(unsafe.Pointer(&value)), 4)
	}
	if code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
