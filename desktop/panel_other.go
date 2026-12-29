//go:build !windows || !amd64

package main

func nativePanelWindow() uintptr               { return 0 }
func launchNativePanel(string) <-chan struct{} { return nil }
func closeNativePanel()                        {}
