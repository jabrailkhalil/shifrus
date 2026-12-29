//go:build !windows

package browser

import "errors"

const HasPicker = false

func checkPrivate(string, string) error { return nil }

func WindowBrowsers([]Browser, int) []string { return nil }
func DefaultBrowser([]Browser) string        { return "" }

func IconPNG(_ Browser) []byte { return nil }

func Pick(_ uintptr, _ bool) (string, error) { return "", errors.New("picker unavailable") }
func Manual(_ string) (Browser, error)       { return Browser{}, errors.New("manual browser unavailable") }
