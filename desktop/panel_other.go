//go:build !windows || !amd64

package main

import (
	"context"
	"errors"
	"net/http"
)

func addPanelSmokeProbe(_ *http.ServeMux, html []byte) []byte { return html }
func validatePanelSmoke() error                               { return nil }
func runPanelSmoke(context.Context, string, *panelAccess) error {
	return errors.New("native Windows panel unavailable")
}

func nativePanelWindow() uintptr                             { return 0 }
func launchNativePanel(string, *panelAccess) <-chan struct{} { return nil }
func closeNativePanel()                                      {}
