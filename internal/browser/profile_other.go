//go:build !darwin

package browser

import "os"

func trustedProfileDir(string) error      { return nil }
func trustedProfileFile(os.FileInfo) bool { return true }
func checkDataPolicy(Browser) error       { return nil }
func checkPrivateInstall(Browser) error   { return nil }
