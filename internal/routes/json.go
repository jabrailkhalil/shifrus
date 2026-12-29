package routes

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Domain-only routing subset of Xray and sing-box. An earlier condition we
// cannot evaluate (e.g. GeoIP or a remote ruleset) makes the result unknown.
type fields = map[string]json.RawMessage

func text(raw json.RawMessage) string { var s string; _ = json.Unmarshal(raw, &s); return s }
func values(raw json.RawMessage) []string {
	var result []string
	if json.Unmarshal(raw, &result) == nil {
		return result
	}
	if s := text(raw); s != "" {
		return []string{s}
	}
	return nil
}

func jsonProfile(data []byte) profile {
	var c struct {
		Outbounds []struct{ Tag, Protocol, Type string }
		Routing   struct{ Rules []fields }
		Route     struct {
			Rules []fields
			Final string
		}
	}
	if json.Unmarshal(data, &c) != nil || len(c.Outbounds) == 0 {
		return profile{}
	}
	xray := c.Outbounds[0].Protocol != ""
	routes, final := c.Route.Rules, c.Route.Final
	if xray {
		routes = c.Routing.Rules
		final = ""
	}
	if len(routes) > 15000 {
		return profile{}
	}
	if final == "" {
		final = c.Outbounds[0].Tag
	}
	tags := map[string]path{}
	for _, out := range c.Outbounds {
		protocol := out.Type
		if xray {
			protocol = out.Protocol
		}
		switch protocol {
		case "direct", "freedom":
			tags[out.Tag] = direct
		case "block", "blackhole", "dns":
			tags[out.Tag] = blocked
		case "", "selector", "urltest", "loopback":
			tags[out.Tag] = unknown
		default:
			tags[out.Tag] = proxy(out.Tag)
		}
	}
	get := func(key string) path {
		if v, ok := tags[key]; ok && key != "" {
			return v
		}
		return unknown
	}
	p := profile{split: len(routes) > 0}
	p.lookup = func(host, process string) path {
		for _, rule := range routes {
			action := text(rule["action"])
			if !xray && (action == "sniff" || action == "resolve" || action == "hijack-dns") {
				continue
			}
			unmatched, uncertain := false, false
			for k, v := range rule {
				switch k {
				case "outbound", "outboundTag", "action":
					continue
				case "type":
					if text(v) != "field" {
						uncertain = true
					}
					continue
				case "network":
					tcp := false
					for _, s := range values(v) {
						if strings.Contains(s, "tcp") {
							tcp = true
						}
					}
					if !tcp {
						unmatched = true
					}
					continue
				case "port":
					if string(v) == "443" || text(v) == "443" {
						continue
					}
					if string(v) == "53" || text(v) == "53" {
						unmatched = true
					} else {
						uncertain = true
					}
					continue
				case "domain", "domain_suffix", "domain_keyword", "domain_regex", "process_name", "process_path":
				default:
					uncertain = true
					continue
				}
				opts := values(v)
				hit, maybe := false, len(opts) == 0
				for _, val := range opts {
					method := k
					if xray && k == "domain" {
						prefix, body, ok := strings.Cut(val, ":")
						if !ok {
							method = "domain_keyword"
						} else {
							method = map[string]string{"full": "domain", "domain": "domain_suffix", "regexp": "domain_regex", "keyword": "domain_keyword"}[prefix]
							val = body
						}
					}
					switch method {
					case "domain":
						hit = strings.EqualFold(host, val)
					case "domain_suffix":
						hit = suffix(host, val)
					case "domain_keyword":
						hit = strings.Contains(host, strings.ToLower(val))
					case "domain_regex":
						ok, valid := matchPattern(val, host)
						hit = ok
						maybe = maybe || !valid
					case "process_name":
						hit = strings.EqualFold(filepath.Base(process), val)
						maybe = maybe || process == ""
					case "process_path":
						hit = strings.EqualFold(process, val)
						maybe = maybe || process == ""
					default:
						maybe = true
					}
					if hit {
						break
					}
				}
				if !hit && maybe {
					uncertain = true
				} else if !hit {
					unmatched = true
				}
			}
			if _, inv := rule["invert"]; inv {
				return unknown
			}
			if unmatched {
				continue
			}
			if uncertain {
				return unknown
			}
			if xray {
				return get(text(rule["outboundTag"]))
			}
			if action == "reject" {
				return blocked
			}
			if action != "" && action != "route" {
				return unknown
			}
			return get(text(rule["outbound"]))
		}
		return get(final)
	}
	return p
}
