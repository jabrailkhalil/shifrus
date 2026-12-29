package main

import (
	"os"
	"path/filepath"
)

var macPreferences = []settingSpec{
	{id: "recents", path: "com.apple.dock", name: "show-recents", limited: 0},
	{id: "network", path: "com.apple.desktopservices", name: "DSDontWriteNetworkStores", limited: 1},
	{id: "usb", path: "com.apple.desktopservices", name: "DSDontWriteUSBStores", limited: 1},
	{id: "cloud", path: "NSGlobalDomain", name: "NSDocumentSaveNewDocumentsToCloud", limited: 0},
}

// Set the platform catalogue once before even the browser's native host starts.
// Config files from another OS must never be treated as valid restore records.
func configurePlatform() {
	preferences = macPreferences
	privacySettings = macSettings
}

type macStore struct{}

func newControls() *controls {
	var path string
	if dir, err := os.UserConfigDir(); err == nil && filepath.IsAbs(dir) {
		path = filepath.Join(dir, "shifrus", "privacy-undo.json")
	}
	return &controls{store: macStore{}, historyFile: path}
}

func (macStore) managed(s settingSpec) (bool, error) {
	value := preferenceValue(s, -2)
	if value == -3 {
		return true, nil
	}
	if value < -1 {
		return false, os.ErrPermission
	}
	return false, nil
}

func (macStore) read(s settingSpec) (int, error) {
	value := preferenceValue(s, -2)
	if value < -1 {
		return 0, os.ErrPermission
	}
	return value, nil
}

func (store macStore) replace(s settingSpec, from, to int) error {
	if to < -1 || to > 1 {
		return os.ErrInvalid
	}
	if current, err := store.read(s); err != nil || current != from {
		return errMismatch
	}
	if preferenceValue(s, to) != to {
		return os.ErrPermission
	}
	return nil
}
