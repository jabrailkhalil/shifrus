//go:build !darwin

package main

import "net/http"

func registerMacBridge(*http.ServeMux) func() { return func() {} }
