//go:build !windows && !darwin

package browser

func checkPrivate(string, string) error { return nil }
func checkDataPolicy(Browser) error     { return nil }
func checkPrivateInstall(Browser) error { return nil }
