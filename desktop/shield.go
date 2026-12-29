package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/txn2/txeh"
)

const shieldStart = "# Shifrus tracking filter begin v1 "
const shieldEnd = "# Shifrus tracking filter end v1"
const shieldTag = "# Shifrus tracking filter"
const shieldMax = 1024 * 1024

var (
	errConflict     = errors.New("changed")
	errModified     = errors.New("modified")
	errFormat       = errors.New("format")
	errChoice       = errors.New("invalid")
	errElevation    = errors.New("elevation")
	errDenied       = errors.New("denied")
	errVerification = errors.New("verify")
)

func shieldDigest(buf []byte) string { return fmt.Sprintf("%x", sha256.Sum256(buf)) }

type shieldView struct {
	Revision string       `json:"revision,omitempty"`
	Rules    []shieldRule `json:"rules,omitempty"`
	Active   []string     `json:"active,omitempty"`
	Existing []string     `json:"existing,omitempty"`
	Error    string       `json:"error,omitempty"`
}
type shieldFile struct {
	user []byte
	view shieldView
}

// An existing block is removable only if the tags, paired addresses and
// checksum all agree. Never silently discard manual edits or unrelated lines.
func shieldParse(data []byte) (shieldFile, error) {
	var f shieldFile
	if len(data) > shieldMax || bytes.IndexByte(data, 0) >= 0 {
		return f, errFormat
	}
	f.user = data
	f.view.Revision = shieldDigest(data)
	f.view.Rules = shieldRules
	if count := bytes.Count(data, []byte(shieldTag)); count > 0 {
		if count != 2 {
			return f, errModified
		}
		start := bytes.Index(data, []byte(shieldTag))
		end := bytes.Index(data, []byte(shieldEnd))
		if start < 2 || end <= start || !bytes.HasPrefix(data[start:], []byte(shieldStart)) || string(data[start-2:start]) != "\r\n" {
			return f, errModified
		}
		after := end + len(shieldEnd)
		if !bytes.HasPrefix(data[after:], []byte("\r\n")) {
			return f, errModified
		}
		after += 2
		block := data[start:end]
		lineEnd := bytes.Index(block, []byte("\r\n"))
		if lineEnd != len(shieldStart)+64 {
			return f, errModified
		}
		payload := block[lineEnd+2:]
		if shieldDigest(payload) != string(block[len(shieldStart):lineEnd]) || len(payload) == 0 || !bytes.HasSuffix(payload, []byte("\r\n")) {
			return f, errModified
		}
		lines := strings.Split(string(payload[:len(payload)-2]), "\r\n")
		if len(lines)%2 != 0 {
			return f, errModified
		}
		previous := ""
		for i := 0; i < len(lines); i += 2 {
			host, ok := strings.CutPrefix(lines[i], "0.0.0.0 ")
			if !ok || host <= previous || !validEndpoint(host) || lines[i+1] != ":: "+host {
				return f, errModified
			}
			f.view.Active = append(f.view.Active, host)
			previous = host
		}
		prefix := data[:start-2]
		if len(prefix) > 0 && after < len(data) && prefix[len(prefix)-1] != '\n' {
			prefix = data[:start]
		}
		f.user = append(bytes.Clone(prefix), data[after:]...)
	}
	// Use txeh only for reading aliases. Its renderer would reformat user data.
	parsed, err := txeh.ParseHostsFromString(strings.TrimPrefix(string(f.user), "\ufeff"))
	if err != nil {
		return f, errFormat
	}
	taken := make(map[string]bool)
	for _, line := range parsed {
		for _, name := range line.Hostnames {
			taken[strings.TrimSuffix(strings.ToLower(name), ".")] = true
		}
	}
	for _, r := range shieldRules {
		if taken[r.Host] {
			f.view.Existing = append(f.view.Existing, r.Host)
		}
	}
	sort.Strings(f.view.Existing)
	return f, nil
}

func validEndpoint(h string) bool {
	if len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

func (f shieldFile) render(requested []string) ([]byte, error) {
	if len(requested) == 0 {
		return bytes.Clone(f.user), nil
	}
	if len(requested) > len(shieldRules) {
		return nil, errChoice
	}
	known := map[string]bool{}
	for _, r := range shieldRules {
		known[r.Host] = true
	}
	for _, name := range f.view.Existing {
		delete(known, name)
	}
	sorted := append([]string(nil), requested...)
	sort.Strings(sorted)
	var payload bytes.Buffer
	for _, host := range sorted {
		if !known[host] || !validEndpoint(host) {
			return nil, errChoice
		}
		delete(known, host)
		fmt.Fprintf(&payload, "0.0.0.0 %s\r\n:: %s\r\n", host, host)
	}
	var output bytes.Buffer
	output.Write(f.user)
	fmt.Fprintf(&output, "\r\n%s%s\r\n", shieldStart, shieldDigest(payload.Bytes()))
	output.Write(payload.Bytes())
	fmt.Fprintf(&output, "%s\r\n", shieldEnd)
	if output.Len() > shieldMax {
		return nil, errFormat
	}
	return output.Bytes(), nil
}

// The elevated operation accepts a revision and a fixed-size bit mask only.
// No arbitrary hosts, paths, command fragments or upstream servers.
func shieldMask(names []string) (string, error) {
	flags := make([]byte, (len(shieldRules)+7)/8)
	lookup := map[string]int{}
	for i, r := range shieldRules {
		lookup[r.Host] = i
	}
	for _, name := range names {
		i, ok := lookup[name]
		if !ok {
			return "", errChoice
		}
		flags[i/8] |= byte(1 << (i % 8))
		delete(lookup, name)
	}
	return hex.EncodeToString(flags), nil
}

func shieldDecode(encoded string) ([]string, error) {
	size := (len(shieldRules) + 7) / 8
	if len(encoded) != size*2 {
		return nil, errChoice
	}
	bits, err := hex.DecodeString(encoded)
	if err != nil {
		return nil, errChoice
	}
	var selected []string
	for i := 0; i < len(bits)*8; i++ {
		if bits[i/8]&(1<<(i%8)) != 0 {
			if i >= len(shieldRules) {
				return nil, errChoice
			}
			selected = append(selected, shieldRules[i].Host)
		}
	}
	return selected, nil
}
