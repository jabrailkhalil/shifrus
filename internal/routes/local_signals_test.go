package routes

import (
	"net"
	"testing"
)

func TestLocalProxySignalsRemainConservative(t *testing.T) {
	for _, feature := range []proxyFlags{httpEnabled, httpsEnabled, socksEnabled, pacEnabled, discoveryEnabled, activeProxy, activeProxy | unreadable} {
		s := localSignals(signals{}, nil, false, feature)
		if !s.proxy || !s.uncertain || s.tunnel {
			t.Fatal("proxy signal lost")
		}
		general := compare(s, profile{}, "", "", "", services)
		if !general.Proxy || general.Status != "possible" {
			t.Fatal("system proxy was reported as a known route")
		}
		site := compare(s, profile{}, services[1], "", "", services)
		if _, mask, _ := site.ClockPlan(); site.Status != "unknown" || mask != 0 || site.Allowed(services[0]) {
			t.Fatal("unknown routing was approved")
		}
	}
}

func TestLocalSignalFailureIsNotDirectRouting(t *testing.T) {
	for _, s := range []signals{
		localSignals(signals{}, nil, true, 0),
		localSignals(signals{}, nil, false, unreadable),
		localSignals(signals{uncertain: true}, nil, false, 0),
	} {
		if s.proxy || !s.uncertain || compare(s, profile{}, "", "", "", services).Status != "possible" {
			t.Fatal("unreadable settings must not imply a known path or an enabled proxy")
		}
	}
	clean := localSignals(signals{}, nil, false, 0)
	if clean != (signals{}) || compare(clean, profile{}, "", "", "", services).Status != "service" {
		t.Fatal("no system proxy or interface signal")
	}
}

func TestLocalTunnelAndEnvironmentArePreserved(t *testing.T) {
	for _, prefix := range []string{"utun", "tun", "ppp", "wg", "tailscale", "VPN"} {
		interfaces := []net.Interface{{Name: prefix + "1", Flags: net.FlagUp}}
		s := localSignals(signals{proxy: true}, interfaces, false, 0)
		if !s.proxy || !s.tunnel {
			t.Fatal("existing signals were overwritten")
		}
		if !localSignals(signals{}, interfaces, false, pacEnabled).tunnel {
			t.Fatal("system proxy masked the tunnel")
		}
		interfaces[0].Flags = 0
		if localSignals(signals{}, interfaces, false, 0).tunnel {
			t.Fatal("inactive interface classified as a tunnel")
		}
	}
}
