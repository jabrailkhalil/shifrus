package main

import (
	"context"
	"os"
	"testing"
)

func TestDNSChecksBothFamilies(t *testing.T) {
	a := &dnsRecord{Kind: 1, Size: 4}
	if checkRecord(a, 1) != sink || checkRecord(a, 28) != notVerified {
		t.Fatal("IPv4")
	}
	a.Next = &dnsRecord{Kind: 1, Size: 4, Data: [16]byte{192, 0, 2, 1}}
	if checkRecord(a, 1) != address {
		t.Fatal("later real address")
	}
	v := &dnsRecord{Kind: 28, Size: 16}
	if checkRecord(v, 28) != sink {
		t.Fatal("IPv6")
	}
	v.Data[15] = 1
	if checkRecord(v, 28) != address {
		t.Fatal("loopback is not our sink")
	}
	v.Size = 12
	if checkRecord(v, 28) != notVerified {
		t.Fatal("truncated")
	}
	r := auditRules(context.Background(), []string{"ok", "bad", "missing"}, func(n string, k uint16) recordCheck {
		if n == "missing" && k == 1 {
			return notVerified
		}
		if n == "bad" && k == 28 {
			return address
		}
		return sink
	})
	if r.Active != 3 || r.Verified != 1 || r.Conflict != 1 || r.Unknown != 1 {
		t.Fatal(r)
	}
}
func TestLocalRuleAudit(t *testing.T) {
	if os.Getenv("SHIFRUS_READ_LOCAL_DNS") != "1" {
		t.Skip("requires existing Windows rules")
	}
	file, e := readSystemShield()
	if e != nil {
		t.Fatal(e)
	}
	r := auditRules(context.Background(), file.view.Active, localDNS)
	t.Logf("active=%d verified=%d conflict=%d unknown=%d", r.Active, r.Verified, r.Conflict, r.Unknown)
	if r.Active == 0 || r.Verified != r.Active {
		t.Error("some cache entries are unverified")
	}
}
