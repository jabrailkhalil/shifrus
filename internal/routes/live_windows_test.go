package routes

import (
	"os"
	"testing"

	"shifrus/internal/geo"
)

func TestWindowsRoutingSignals(t *testing.T) {
	for _, tt := range []struct {
		s  signals
		ok bool
	}{
		{signals{client: "FlClash", proxy: true}, false},
		{signals{client: "FlClash", tunnel: true, proxy: true}, true},
		{signals{client: "Clash Verge", tunnel: true}, true},
		{signals{client: "v2rayN", tunnel: true, uncertain: true}, false},
		{signals{}, false},
	} {
		if tt.s.canUseClientRules() != tt.ok {
			t.Error(tt.s)
		}
	}
}

func BenchmarkLocalRouting(b *testing.B) {
	if os.Getenv("SHIFRUS_ROUTE_TEST") != "1" {
		b.Skip("requires a local VPN client")
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = Check("claude.ai", "firefox.exe", "Shifrus.exe", geo.Providers())
	}
}

// Explicit local check. No outbound traffic and no logging of proxy details.
func TestLocalRouting(t *testing.T) {
	if os.Getenv("SHIFRUS_ROUTE_TEST") != "1" {
		t.Skip("requires a local VPN client")
	}
	s, p := discover()
	t.Log("source", s.client, "TUN", s.tunnel, "proxy", s.proxy, "ambiguous", s.uncertain, "split", p.split, "DNS", p.hosts)
	for _, domain := range []string{"claude.ai", "chatgpt.com", "get.geojs.io", "github.com"} {
		report := compare(s, p, domain, "firefox.exe", "Shifrus.exe", geo.Providers())
		t.Log(domain, report.Status, report.Target, report.Lookups)
	}
}
