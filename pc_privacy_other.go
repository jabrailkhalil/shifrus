//go:build !windows

package main

import "errors"

func snapshotConnections() (connectionSummary, error) {
	return connectionSummary{}, errors.New("unavailable")
}
func openPrivacySetting(string) bool { return false }
