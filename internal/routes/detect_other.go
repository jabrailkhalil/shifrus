//go:build !windows

package routes

import "net"

func discover() (signals, profile) {
	interfaces, err := net.Interfaces()
	return localSignals(environment(), interfaces, err != nil, systemProxyFlags()), profile{}
}
