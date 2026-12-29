//go:build darwin && !cgo

package main

func preferenceValue(settingSpec, int) int { return -2 }
func confirmExitFailure(string) bool       { return false }
