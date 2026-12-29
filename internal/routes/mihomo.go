package routes

import (
	"bytes"
	"crypto/sha256"
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

type ruleSet struct {
	Behavior string   `yaml:"behavior"`
	Format   string   `yaml:"format"`
	Path     string   `yaml:"path"`
	Payload  []string `yaml:"payload"`
}

type config struct {
	Mode   string   `yaml:"mode"`
	Rules  []string `yaml:"rules"`
	Groups []struct {
		Name    string
		Type    string
		Proxies []string
	} `yaml:"proxy-groups"`
	Providers map[string]ruleSet `yaml:"rule-providers"`
	DNS       struct {
		Enabled bool  `yaml:"enable"`
		Hosts   *bool `yaml:"use-system-hosts"`
		Local   *bool `yaml:"use-hosts"`
	} `yaml:"dns"`
}

func domainSet(v ruleSet, read func(string) []byte) domains {
	if v.Behavior != "domain" {
		return nil
	}
	if v.Path != "" {
		data := read(v.Path)
		if len(data) == 0 {
			return nil
		}
		switch v.Format {
		case "mrs":
			return readMRS(data)
		case "text":
			v.Payload = strings.Split(string(data), "\n")
		case "", "yaml":
			var contents struct{ Payload []string }
			if yaml.Unmarshal(data, &contents) != nil {
				return nil
			}
			v.Payload = contents.Payload
		default:
			return nil
		}
	}
	d := make(domains)
	for _, line := range v.Payload {
		h := strings.TrimSpace(strings.ToLower(line))
		if h == "" || strings.HasPrefix(h, "#") {
			continue
		}
		if strings.ContainsAny(h, "* ,/\t") {
			return nil
		}
		if strings.HasPrefix(h, ".") {
			h = "+" + h
		}
		if strings.HasPrefix(h, "+.") {
			d[h[2:]] = true
		}
		d[h] = true
	}
	if len(d) == 0 {
		return nil
	}
	return d
}

func destination(name string) path {
	switch strings.ToLower(name) {
	case "direct":
		return direct
	case "reject", "reject-drop", "reject-tinygif", "block", "blackhole":
		return blocked
	case "pass", "compatible", "":
		return unknown
	default:
		return proxy(name)
	}
}

// Ignore only common non-public address exclusions when estimating public
// sites. Arbitrary destination IP, DNS, geosite and logical conditions cannot
// be proved from a name alone. Never skip one to report MATCH as certain.
func nonPublic(cidr string) bool {
	p, e := netip.ParsePrefix(cidr)
	if e != nil {
		return false
	}
	for _, network := range []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "255.255.255.255/32", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8"} {
		sub := netip.MustParsePrefix(network)
		if sub.Bits() <= p.Bits() && sub.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func matchPattern(pattern, value string) (bool, bool) {
	if value == "" || len(pattern) > 500 {
		return false, false
	}
	ok, err := regexp.MatchString(pattern, value)
	return ok, err == nil
}

// Cache only typed routing fields. Never cache YAML, proxy credentials,
// inspected sites, results or the active selection. Re-read all files each
// time so an edit or a profile switch takes effect before the next request.
var lastConfig struct {
	sync.Mutex
	id    [32]byte
	value *config
}

func parseConfig(data []byte) *config {
	if len(data) == 0 || len(data) > 4<<20 {
		return nil
	}
	key := sha256.Sum256(data)
	lastConfig.Lock()
	defer lastConfig.Unlock()
	if lastConfig.id == key && lastConfig.value != nil {
		return lastConfig.value
	}
	var c config
	if yaml.Unmarshal(data, &c) != nil || len(c.Rules) > 30000 {
		return nil
	}
	lastConfig.id, lastConfig.value = key, &c
	return &c
}

func mihomo(data []byte, selected map[string]string, read func(string) []byte) profile {
	c := parseConfig(data)
	if c == nil {
		return profile{}
	}
	p := profile{}
	if c.DNS.Enabled {
		p.hosts = "enabled"
		for _, v := range []*bool{c.DNS.Hosts, c.DNS.Local} {
			if v != nil && !*v {
				p.hosts = "disabled"
			}
		}
	}
	actions := map[path]bool{}
	for _, line := range c.Rules {
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			continue
		}
		last := len(fields) - 1
		if fields[last] == "no-resolve" {
			last--
		}
		a := destination(strings.TrimSpace(fields[last]))
		if a != blocked && a != unknown {
			actions[a] = true
		}
	}
	p.split = len(actions) > 1
	groups := map[string]bool{}
	for _, g := range c.Groups {
		groups[g.Name] = true
	}
	resolve := func(name string) path {
		for i := 0; i <= len(selected); i++ {
			if next, ok := selected[name]; ok {
				name = next
				continue
			}
			if groups[name] {
				// One static group is comparable only as a policy, not as an exit IP.
				for _, g := range c.Groups {
					if g.Name == name {
						for _, node := range g.Proxies {
							if strings.EqualFold(node, "DIRECT") {
								return unknown
							}
						}
					}
				}
			}
			return destination(name)
		}
		return unknown
	}
	if c.Mode == "direct" || c.Mode == "global" {
		p.split = false
		p.uniform = true
		p.lookup = func(string, string) path {
			if c.Mode == "direct" {
				return direct
			}
			return resolve(selected["GLOBAL"])
		}
		return p
	}
	if (c.Mode != "" && c.Mode != "rule") || len(c.Rules) == 0 {
		return p
	}
	cache := map[string]domains{}
	patterns := map[string]*regexp.Regexp{}
	match := func(pattern, value string) (bool, bool) {
		if value == "" || len(pattern) > 500 {
			return false, false
		}
		re, ok := patterns[pattern]
		if !ok {
			if len(patterns) >= 128 {
				return false, false
			}
			re, _ = regexp.Compile(pattern)
			patterns[pattern] = re
		}
		if re == nil {
			return false, false
		}
		return re.MatchString(value), true
	}
	p.lookup = func(h, process string) path {
		for _, rule := range c.Rules {
			f := strings.Split(rule, ",")
			for i := range f {
				f[i] = strings.TrimSpace(f[i])
			}
			if len(f) < 2 {
				return unknown
			}
			op, v := strings.ToUpper(f[0]), f[1]
			if op == "MATCH" {
				return resolve(v)
			}
			if len(f) < 3 {
				return unknown
			}
			yes, known := false, true
			switch op {
			case "DOMAIN":
				yes = strings.EqualFold(h, v)
			case "DOMAIN-SUFFIX":
				yes = suffix(h, v)
			case "DOMAIN-KEYWORD":
				yes = strings.Contains(h, strings.ToLower(v))
			case "DOMAIN-REGEX":
				yes, known = match(v, h)
			case "PROCESS-NAME":
				yes = strings.EqualFold(filepath.Base(process), v)
				known = process != ""
			case "PROCESS-PATH":
				yes = strings.EqualFold(process, v)
				known = process != ""
			case "PROCESS-NAME-REGEX":
				if process == "" {
					return unknown
				}
				yes, known = match(v, filepath.Base(process))
			case "PROCESS-PATH-REGEX":
				yes, known = match(v, process)
			case "NETWORK":
				yes = strings.EqualFold(v, "tcp")
			case "DST-PORT":
				yes = v == "443"
				known = !strings.ContainsAny(v, "-/")
			case "IP-CIDR", "IP-CIDR6":
				known = nonPublic(v)
			case "RULE-SET":
				// This is a domain estimate for HTTPS. IP-only providers can
				// still change the result at connection time, after DNS.
				if c.Providers[v].Behavior == "ipcidr" {
					continue
				}
				set, cached := cache[v]
				if !cached {
					set = domainSet(c.Providers[v], read)
					cache[v] = set
				}
				if set == nil {
					return unknown
				}
				yes = set.contains(h)
			case "AND":
				if strings.HasPrefix(strings.ToLower(rule), "and,((network,udp),") {
					continue
				}
				return unknown
			default:
				return unknown
			}
			if !known {
				return unknown
			}
			if yes {
				return resolve(f[2])
			}
		}
		return unknown
	}
	return p
}
func suffix(h, v string) bool {
	v = strings.TrimPrefix(strings.ToLower(v), ".")
	return h == v || strings.HasSuffix(h, "."+v)
}

func yamlProfile(raw []byte, selected map[string]string, read func(string) []byte) profile {
	return mihomo(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), selected, read)
}
