//go:build !windows && (!darwin || !cgo)

package browser

func IconPNG(Browser) []byte { return nil }
