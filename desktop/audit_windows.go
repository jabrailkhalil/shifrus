package main

import (
	"context"
	"net/http"
	"shifrus/internal/browser"
	"syscall"
	"unsafe"
)

var (
	dnsLibrary    = browser.SystemDLL("dnsapi.dll")
	queryLocalDNS = dnsLibrary.NewProc("DnsQuery_W")
	freeDNS       = dnsLibrary.NewProc("DnsFree")
)

type dnsRecord struct {
	Next                 *dnsRecord
	Name                 *uint16
	Kind, Size           uint16
	Flags, TTL, Reserved uint32
	Data                 [16]byte
}
type recordCheck int

const (
	notVerified recordCheck = iota
	sink
	address
)

func checkRecord(list *dnsRecord, kind uint16) recordCheck {
	count := 0
	result := notVerified
	size := 4
	if kind == 28 {
		size = 16
	}
	for p := list; p != nil; p = p.Next {
		count++
		if count > 128 {
			return notVerified
		}
		if p.Kind != kind {
			continue
		}
		if int(p.Size) != size {
			return notVerified
		}
		for _, v := range p.Data[:size] {
			if v != 0 {
				return address
			}
		}
		result = sink
	}
	return result
}

// DNS_QUERY_NO_WIRE_QUERY makes this a local cache audit, never an outbound
// request to one of the tracked services. No user-provided hostname is accepted.
func localDNS(name string, kind uint16) recordCheck {
	if queryLocalDNS.Find() != nil || freeDNS.Find() != nil {
		return notVerified
	}
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return notVerified
	}
	var list *dnsRecord
	const cacheOnly = 0x10
	code, _, _ := queryLocalDNS.Call(uintptr(unsafe.Pointer(ptr)), uintptr(kind), cacheOnly, 0, uintptr(unsafe.Pointer(&list)), 0)
	if list != nil {
		defer freeDNS.Call(uintptr(unsafe.Pointer(list)), 1)
	} // DnsFreeRecordList
	if code != 0 {
		return notVerified
	}
	return checkRecord(list, kind)
}

type dnsAudit struct {
	Active   int    `json:"active"`
	Verified int    `json:"verified"`
	Conflict int    `json:"conflict"`
	Unknown  int    `json:"unknown"`
	Error    string `json:"error,omitempty"`
}

func auditRules(ctx context.Context, names []string, query func(string, uint16) recordCheck) dnsAudit {
	report := dnsAudit{Active: len(names)}
	for _, name := range names {
		if ctx.Err() != nil {
			return dnsAudit{Error: "cancelled"}
		}
		a, aaaa := query(name, 1), query(name, 28)
		switch {
		case a == address || aaaa == address:
			report.Conflict++
		case a == sink && aaaa == sink:
			report.Verified++
		default:
			report.Unknown++
		}
	}
	return report
}
func (s *shieldService) audit(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !s.mu.TryLock() {
		writeJSON(w, 409, dnsAudit{Error: "busy"})
		return
	}
	defer s.mu.Unlock()
	file, err := s.read()
	if err != nil {
		writeJSON(w, 409, dnsAudit{Error: shieldError(err)})
		return
	}
	result := auditRules(r.Context(), file.view.Active, localDNS)
	check, err := s.read()
	if err != nil || check.view.Revision != file.view.Revision {
		writeJSON(w, 409, dnsAudit{Error: "changed"})
		return
	}
	writeJSON(w, 200, result)
}
