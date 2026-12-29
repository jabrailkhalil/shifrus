package routes

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

var services = []string{"check.example", "backup.example", "fallback.example"}

func assess(p profile, site string) Report {
	return compare(signals{client: "test"}, p, site, "firefox.exe", "shifrus.exe", services)
}
func sample(raw string) profile {
	return yamlProfile([]byte(raw), nil, func(string) []byte { return nil })
}
func TestRuleOrder(t *testing.T) {
	p := sample("mode: rule\ndns: {enable: true, use-system-hosts: true}\nrules:\n  - DOMAIN,blocked.example,REJECT\n  - DOMAIN-SUFFIX,work.example,blue\n  - DOMAIN,check.example,green\n  - DOMAIN,backup.example,blue\n  - MATCH,DIRECT\n")
	for _, tt := range []struct{ host, status, route, allowed string }{
		{"mail.work.example", "match", "proxy", services[1]},
		{"notwork.example", "match", "direct", services[2]},
		{"blocked.example", "blocked", "blocked", ""},
		{"check.example", "match", "proxy", services[0]},
	} {
		r := assess(p, tt.host)
		if !r.Split || r.Status != tt.status || r.Target != tt.route || r.Hosts != "enabled" {
			t.Fatal(tt, r)
		}
		for _, h := range services {
			if r.Allowed(h) != (tt.allowed == h) {
				t.Fatal(tt, r)
			}
		}
		if r.Allowed("other.example") {
			t.Fatal("unexpected fallback")
		}
	}
}
func TestProcessAndUnknownRules(t *testing.T) {
	for _, tt := range []struct{ rule, status string }{
		{"PROCESS-NAME,firefox.exe,B", "different"},
		{"PROCESS-NAME-REGEX,(?i)^firefox[.]exe$,B", "different"},
		{"PROCESS-NAME,shifrus.exe,B", "different"},
		{"DOMAIN-SUFFIX,example,A", "match"},
		{"RULE-SET,absent,A", "unknown"},
		{"GEOIP,XX,A", "unknown"},
		{"DOMAIN-REGEX,[[,B", "unknown"},
		{"IP-CIDR,8.0.0.0/8,A", "unknown"},
		{"IP-CIDR,127.0.0.0/8,DIRECT", "match"},
		{"MATCH,REJECT", "blocked"},
	} {
		p := sample("rules:\n  - " + tt.rule + "\n  - MATCH,DIRECT\n")
		if r := assess(p, "site.example"); r.Status != tt.status {
			t.Error(tt, r)
		}
	}
}
func TestJSONRules(t *testing.T) {
	for _, tt := range []struct{ raw, want string }{
		{`{"outbounds":[{"protocol":"freedom","tag":"free"},{"protocol":"vmess","tag":"work"}],"routing":{"rules":[{"type":"field","domain":["domain:site.example"],"outboundTag":"work"}]}}`, "different"},
		{`{"outbounds":[{"type":"direct","tag":"d"},{"type":"socks","tag":"p"}],"route":{"final":"d","rules":[{"domain_suffix":["site.example"],"outbound":"p"}]}}`, "different"},
		{`{"outbounds":[{"type":"direct","tag":"d"}],"route":{"rules":[{"rule_set":["opaque"],"outbound":"d"}]}}`, "unknown"},
		{`{"outbounds":[{"type":"direct","tag":"d"}],"route":{"rules":[{"domain":"site.example","action":"reject"}]}}`, "blocked"},
		{`{"outbounds":[{"type":"direct","tag":"d"}],"route":{"rules":[{"process_name":["shifrus.exe"],"outbound":"d"}]}}`, "match"},
		{`{"outbounds":[{"protocol":"freedom","tag":"d"}],"routing":{"rules":[{"domain":["geosite:private"],"outboundTag":"d"}]}}`, "unknown"},
		{`{"broken":`, "unknown"},
	} {
		if r := assess(jsonProfile([]byte(tt.raw)), "site.example"); r.Status != tt.want {
			t.Error(r, tt.want)
		}
	}
}
func TestProviderScope(t *testing.T) {
	root := t.TempDir()
	if os.Mkdir(filepath.Join(root, "rules"), 0700) != nil {
		t.Fatal("mkdir")
	}
	if os.WriteFile(filepath.Join(root, "rules", "a.list"), []byte("+.site.example\n"), 0600) != nil {
		t.Fatal("file")
	}
	load := providerFiles(root)
	for _, file := range []string{"rules/../../no", "../a.list", "profiles/private.json", "accepted.json", "rules/http:secret"} {
		if load(file) != nil {
			t.Error(file)
		}
	}
	raw := []byte("rule-providers:\n  a: {path: rules/a.list, format: text, behavior: domain}\nrules:\n  - RULE-SET,a,work\n  - MATCH,DIRECT")
	if r := assess(yamlProfile(raw, nil, load), "a.site.example"); r.Status != "different" {
		t.Fatal(r)
	}
}
func TestFlClashRevisionAndRedaction(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "accepted"), 0700); err != nil {
		t.Fatal(err)
	}
	body := []byte("dns: {enable: true, use-system-hosts: false}\nrules:\n  - DOMAIN,site.example,group\n  - MATCH,DIRECT")
	write := func(name string, v []byte) {
		if err := os.WriteFile(filepath.Join(root, name), v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("accepted/demo.body", body)
	for _, value := range []string{"private-exit", "DIRECT"} {
		write("accepted.json", []byte(fmt.Sprintf(`{"body":{"generation":"demo","len":%d,"sha256":"%x"},"selection":{"group":%q}}`, len(body), sha256.Sum256(body), value)))
		r := assess(flClash(root), "site.example")
		if (r.Status == "different") != (value == "private-exit") || r.Hosts != "disabled" {
			t.Fatal(r)
		}
		encoded, _ := json.Marshal(r)
		for _, s := range []string{"private-exit", "site.example", "group", root} {
			if strings.Contains(string(encoded), s) {
				t.Fatal("leaked private field")
			}
		}
	}
	write("accepted/demo.body", append(body, 'x'))
	if r := assess(flClash(root), "site.example"); r.Status != "unknown" {
		t.Fatal("unconfirmed revision")
	}
}
func TestMRS(t *testing.T) {
	var b bytes.Buffer
	write := func(n uint64) { _ = binary.Write(&b, binary.BigEndian, n) }
	b.WriteString("MRS\x01\x00")
	write(1)
	write(0)
	b.WriteByte(1)
	name := "abc.example"
	write(1)
	write(1 << len(name))
	var bitmap uint64
	for i := range name {
		bitmap |= 1 << (i*2 + 1)
	}
	write(1)
	write(bitmap | 1<<(2*len(name)))
	write(uint64(len(name)))
	for i := len(name) - 1; i >= 0; i-- {
		b.WriteByte(name[i])
	}
	data := b.Bytes()
	for i := 0; i < len(data); i++ {
		if decodeMRS(data[:i]) != nil {
			t.Fatal("decoded truncated set")
		}
	}
	z, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	set := readMRS(z.EncodeAll(data, nil))
	if !set.contains(name) || set.contains("other."+name) {
		t.Fatal("incorrect domain")
	}
	if readMRS([]byte("not compressed")) != nil {
		t.Fatal("bad frame")
	}
}
func TestGenericRoutes(t *testing.T) {
	for _, s := range []signals{{tunnel: true}, {proxy: true}, {uncertain: true}} {
		if r := compare(s, profile{}, "", "", "", services); r.Status != "possible" {
			t.Error(r)
		}
		if r := compare(s, profile{}, "site.example", "", "", services); r.Status != "unknown" || r.Allowed(services[0]) {
			t.Error(r)
		}
	}
	for _, s := range []string{"127.0.0.1", "https://example.net/", "host", "example.org/token", "a@example.org", "..example.org", "a..b", "-a.com"} {
		if ValidDomain(s) {
			t.Error(s)
		}
	}
	if !ValidDomain("xn--e1afmkfd.xn--p1ai") {
		t.Error("punycode")
	}
}

func TestImplicitRouteOnlyForUniformTunnel(t *testing.T) {
	global := mihomo([]byte("mode: global\n"), map[string]string{"GLOBAL": "work"}, nil)
	for _, tc := range []struct {
		config         profile
		signals        signals
		status, target string
	}{
		{global, signals{tunnel: true}, "service", "proxy"},
		{sample("mode: direct\n"), signals{tunnel: true}, "service", "direct"},
		{global, signals{tunnel: true, proxy: true}, "possible", ""},
		{global, signals{tunnel: true, uncertain: true}, "possible", ""},
		{sample("mode: global\n"), signals{tunnel: true}, "possible", ""},
		{sample("rules:\n  - DOMAIN-SUFFIX,work.example,proxy\n  - MATCH,DIRECT\n"), signals{tunnel: true}, "split", ""},
		{sample("rules:\n  - MATCH,DIRECT\n"), signals{tunnel: true}, "possible", ""},
	} {
		r := compare(tc.signals, tc.config, "", "browser.exe", "shifrus.exe", services)
		if r.Status != tc.status || r.Target != tc.target {
			t.Fatalf("expected %s %s, got %+v", tc.status, tc.target, r)
		}
	}
}
