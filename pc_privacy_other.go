//go:build !windows

package main

import "errors"

func snapshotConnections() (connectionSummary, error) {
	return connectionSummary{}, errors.New("unavailable")
}
func sandboxLauncher() bool          { return false }
func openPrivacySetting(string) bool { return false }
func newControls() *controls         { return &controls{} }
