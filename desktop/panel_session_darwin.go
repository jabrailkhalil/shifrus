//go:build darwin && cgo

package main

/*
#include <stdint.h>
*/
import "C"

import (
	"context"
	"runtime/cgo"
	"strconv"
	"strings"
	"time"
)

// Only AppKit's main queue calls this source. The URL comes from the
// application's listener, never from the renderer or a navigation request.
type macPanelSource struct {
	ctx          context.Context
	access       *panelAccess
	origin       string
	lastRecovery time.Time
}

func (s *macPanelSource) entry(recovery bool) string {
	const prefix = "http://127.0.0.1:"
	port, ok := strings.CutPrefix(s.origin, prefix)
	n, err := strconv.Atoi(port)
	if !ok || err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port ||
		s.ctx.Err() != nil || s.access == nil {
		return ""
	}
	if recovery {
		// If WebKit repeatedly dies, wait for an explicit reopen instead
		// of continually creating processes and issuing invitations.
		if time.Since(s.lastRecovery) < time.Minute {
			return ""
		}
		s.lastRecovery = time.Now()
	}
	url, err := s.access.invite(s.origin + "/#open")
	if err != nil {
		return ""
	}
	return url
}

// Keep this export separate from the Objective-C implementation. cgo copies
// the preamble of a file containing //export into multiple translation units.
//
//export shifrusMacPanelEntry
func shifrusMacPanelEntry(handle C.uintptr_t, recovery C.int) *C.char {
	source := cgo.Handle(handle).Value().(*macPanelSource)
	entry := source.entry(recovery != 0)
	if entry == "" {
		return nil
	}
	return C.CString(entry) // freed by AppKit immediately after conversion
}
