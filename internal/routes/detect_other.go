//go:build !windows

package routes

import (
	"net"
	"strings"
)

func discover() (signals, profile) {
	s := environment()
	interfaces, _ := net.Interfaces()
	for _, it := range interfaces {
		if it.Flags&net.FlagUp == 0 {
			continue
		}
		for _, name := range []string{"utun", "tun", "ppp", "wg", "tailscale", "vpn"} {
			if strings.HasPrefix(strings.ToLower(it.Name), name) {
				s.tunnel = true
			}
		}
	}
	return s, profile{}
}
