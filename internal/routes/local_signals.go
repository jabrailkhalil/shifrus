package routes

import (
	"net"
	"strings"
)

// Only enable bits cross the macOS API boundary. Do not retain proxy
// addresses, credentials, exception lists, interface names or PAC contents.
type proxyFlags uint32

const (
	httpEnabled proxyFlags = 1 << iota
	httpsEnabled
	socksEnabled
	pacEnabled
	discoveryEnabled
	unreadable
	activeProxy = httpEnabled | httpsEnabled | socksEnabled | pacEnabled | discoveryEnabled
)

func localSignals(s signals, interfaces []net.Interface, failed bool, flags proxyFlags) signals {
	// An enabled proxy may affect browsers differently from Go. A failed
	// read must not be interpreted as proof of direct routing either.
	s.proxy = s.proxy || flags&activeProxy != 0
	s.uncertain = s.uncertain || failed || flags != 0
	for _, it := range interfaces {
		if it.Flags&net.FlagUp == 0 {
			continue
		}
		for _, name := range []string{"utun", "tun", "ppp", "wg", "tailscale", "vpn"} {
			if strings.HasPrefix(strings.ToLower(it.Name), name) {
				s.tunnel = true
				break
			}
		}
	}
	return s
}
