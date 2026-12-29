//go:build !windows && !darwin

package main

import (
	"context"
	"errors"
	"net/http"
)

func registerPrivacyTools(context.Context, *http.ServeMux, *appState) func() { return func() {} }

func snapshotConnections() (connectionSummary, error) {
	return connectionSummary{}, errors.New("unavailable")
}
func applyShieldCommand([]string) int { return 1 }
func trackerCount() int               { return -1 }
func sandboxLauncher() bool           { return false }
func openPrivacySetting(string) bool  { return false }
func newControls() *controls          { return &controls{} }
