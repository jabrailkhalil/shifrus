//go:build !windows

package main

import "net/http"

func firefoxNativeEntry([]string) bool { return false }
func newFirefoxBridge() http.Handler   { return http.NotFoundHandler() }
