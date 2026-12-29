//go:build darwin && !cgo

package main

// Cross-compiled CLI builds lack libproc and must fail closed.
func firefoxParentPath() string { return "" }
