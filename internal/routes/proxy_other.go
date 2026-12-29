//go:build !windows && (!darwin || !cgo)

package routes

import "runtime"

func systemProxyFlags() proxyFlags {
	if runtime.GOOS == "darwin" {
		// Without SystemConfiguration we cannot rule out a managed proxy.
		return unreadable
	}
	return 0
}
