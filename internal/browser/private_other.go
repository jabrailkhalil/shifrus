//go:build !windows && !darwin

package browser

func checkPrivate(string, string) error { return nil }
