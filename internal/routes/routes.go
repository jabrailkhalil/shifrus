// Package routes estimates domain routing locally. A rule match describes
// configuration, never a measured egress IP or proof that a tunnel is safe.
package routes

import (
	"hash/maphash"
	"net"
	"strings"
)

type Step struct {
	Host     string `json:"host"`
	Route    string `json:"route"`
	Eligible bool   `json:"eligible"`
}

type Report struct {
	Client string `json:"client,omitempty"`
	Tunnel bool   `json:"tunnel"`
	Proxy  bool   `json:"proxy"`
	Split  bool   `json:"split"`
	Hosts  string `json:"hosts"`
	Status string `json:"status"`
	Target string `json:"target,omitempty"`
	// Process-local identity, never serialized or persisted. Two different
	// proxies can both display as "proxy" while using different routes.
	identity uint64
	Lookups  []Step `json:"lookups"`
}

type path struct{ kind, key string }

var routeSeed = maphash.MakeSeed()

func (r Report) SamePath(other Report, provider string) bool {
	return r.identity == other.identity && r.Status == other.Status &&
		r.Allowed(provider) && other.Allowed(provider)
}

// ClockPlan only describes the two endpoints the Firefox user approved.
// The nonce expires with the native host. It cannot identify a user or site.
func (r Report) ClockPlan() (string, int, uint64) {
	mask := 0
	if r.Status == "match" || r.Status == "service" {
		if r.Allowed("get.geojs.io") {
			mask |= 1
		}
		if r.Allowed("ipwho.is") {
			mask |= 2
		}
	}
	return r.Status, mask, r.identity
}

var direct = path{"direct", "direct"}
var blocked = path{"blocked", ""}
var unknown = path{"unknown", ""}

func proxy(key string) path {
	if key == "" {
		return unknown
	}
	return path{"proxy", key}
}

type profile struct {
	hosts   string
	split   bool
	uniform bool // Explicit client-wide mode, independent of domain and process
	lookup  func(string, string) path
}

type signals struct {
	proxy, tunnel, uncertain bool
	client                   string
}

func ValidDomain(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func (r Report) Allowed(host string) bool {
	for _, step := range r.Lookups {
		if host == step.Host {
			return step.Eligible
		}
	}
	return false
}

// Only expose categories. Paths, outbound names, credentials, proxy addresses
// and configuration contents stay out of the panel and out of logs.
func compare(s signals, p profile, host, browser, self string, services []string) Report {
	r := Report{Client: s.client, Proxy: s.proxy, Tunnel: s.tunnel, Split: p.split, Hosts: "unknown", Status: "unknown"}
	lookup := func(domain, process string) path {
		if p.lookup == nil || s.uncertain {
			return unknown
		}
		return p.lookup(domain, process)
	}
	if p.hosts != "" && !s.uncertain {
		r.Hosts = p.hosts
	}
	target := unknown
	if host != "" {
		target = lookup(host, browser)
		r.Target = target.kind
	}
	var key maphash.Hash
	key.SetSeed(routeSeed)
	add := func(s string) { key.WriteString(s); key.WriteByte(0) }
	add(s.client)
	add(target.kind)
	add(target.key)
	var first path
	different, unclear, usable := false, false, false
	for i, service := range services {
		route := lookup(service, self)
		add(service)
		add(route.kind)
		add(route.key)
		if i == 0 {
			first = route
		} else if route.kind != "unknown" && first.kind != "unknown" && route != first {
			r.Split = true
		}
		ok := route.kind != "blocked"
		if host != "" {
			ok = ok && route.kind != "unknown" && route == target
			if route.kind == "unknown" {
				unclear = true
			} else if route != blocked && route != target {
				different = true
			}
		}
		usable = usable || ok
		r.Lookups = append(r.Lookups, Step{service, route.kind, ok})
	}
	r.identity = key.Sum64()
	switch {
	case target == blocked:
		r.Status = "blocked"
	case host != "" && target == unknown:
		r.Status = "unknown"
	case host != "" && usable:
		r.Status = "match"
	case host != "" && unclear:
		r.Status = "unknown"
	case host != "" && different:
		r.Status = "different"
	case !usable:
		r.Status = "blocked"
	case r.Split:
		r.Status = "split"
	case p.uniform && s.tunnel && !s.proxy && !s.uncertain && (first.kind == "direct" || first.kind == "proxy"):
		// Global/direct mode is the only client-wide rule we can use
		// without a target. A system proxy can still override the browser.
		r.Status = "service"
		r.Target = first.kind
	case s.tunnel || s.proxy || s.client != "" || s.uncertain:
		r.Status = "possible"
	default:
		r.Status = "service"
	}
	return r
}

// CheckClock compares both requests as Firefox, including process rules.
// Without a routing profile or tunnel signals only service time is known.
func CheckClock(host, firefox string) Report {
	s, p := discover()
	if !ValidDomain(host) || firefox == "" {
		return Report{Status: "unknown"}
	}
	if p.lookup == nil && !s.proxy && !s.tunnel && !s.uncertain && s.client == "" {
		host = ""
	}
	return compare(s, p, host, firefox, firefox, []string{"get.geojs.io", "ipwho.is"})
}

func Check(host, browser, self string, services []string) Report {
	return CheckBrowsers(host, []string{browser}, self, services)
}

// Before a browser is selected, compare the installed candidates. If even
// one follows a different rule there is no single site route to display.
func CheckBrowsers(host string, browsers []string, self string, services []string) Report {
	s, p := discover()
	var browser string
	if len(browsers) > 0 {
		browser = browsers[0]
	}
	if host != "" && len(browsers) > 1 && p.lookup != nil {
		first := p.lookup(host, browser)
		for _, candidate := range browsers[1:] {
			if p.lookup(host, candidate) != first {
				lookup := p.lookup
				p.lookup = func(domain, process string) path {
					if domain == host && process == browser {
						return unknown
					}
					return lookup(domain, process)
				}
				break
			}
		}
	}
	return compare(s, p, host, browser, self, services)
}
