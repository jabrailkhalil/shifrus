//go:build darwin

package routes

import "testing"

func TestMacReadOnlyProxySignal(t *testing.T) {
	// No hosts, URL, credentials or profile data. This only reads flags.
	flags := systemProxyFlags()
	if flags & ^(activeProxy|unreadable) != 0 {
		t.Fatal("unexpected system flag")
	}
	s := localSignals(signals{}, nil, false, flags)
	if s.proxy != (flags&activeProxy != 0) || s.uncertain != (flags != 0) {
		t.Fatal("proxy signals not propagated")
	}
}
