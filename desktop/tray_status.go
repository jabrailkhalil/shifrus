package main

import "sync/atomic"

// Only remember the local switch as last inspected under the shield lock.
// No DNS lookups, preference reads or polling from the notification area.
// Browser acknowledgements have their own status in the panel.
var lastLocalShield atomic.Int32
var shieldStatusChanged = func(int) {}

func currentShieldStatus() int { return int(lastLocalShield.Load()) }

func localShieldStatus(v basicView) int {
	if v.Error != "" || v.Partial || (v.Enabled && v.CanApply) {
		return 3
	}
	if v.Revision == "" {
		return 0
	}
	if v.Enabled {
		return 2
	}
	if v.Filter == "reversible" || v.Filter == "limited" {
		return 4
	}
	return 1
}

func publishLocalShield(v basicView) {
	status := localShieldStatus(v)
	if lastLocalShield.Swap(int32(status)) != int32(status) {
		shieldStatusChanged(status)
	}
}
