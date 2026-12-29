package routes

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func readLocal(root, name string, max int64) []byte {
	if !filepath.IsAbs(root) || strings.HasPrefix(root, `\\`) || !filepath.IsLocal(name) || strings.Contains(name, ":") {
		return nil
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil
	}
	defer r.Close()
	st, e := r.Lstat(name)
	if e != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil
	}
	f, e := r.Open(name)
	if e != nil {
		return nil
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil || int64(len(raw)) > max {
		return nil
	}
	return raw
}

// Only local domain providers below the client's rules directories are
// admissible. Do not fetch subscription URLs or follow paths from the API.
func providerFiles(base string) func(string) []byte {
	budget := int64(10 << 20)
	count := 0
	return func(name string) []byte {
		if name == "" || budget <= 0 || count >= 24 {
			return nil
		}
		count++
		name = filepath.FromSlash(name)
		if filepath.IsAbs(name) {
			rel, err := filepath.Rel(base, name)
			if err != nil {
				return nil
			}
			name = rel
		}
		if !filepath.IsLocal(name) {
			return nil
		}
		clean := filepath.ToSlash(filepath.Clean(name))
		if !(strings.HasPrefix(clean, "profiles/providers/") || strings.HasPrefix(clean, "rules/") || strings.HasPrefix(clean, "ruleset/") || strings.HasPrefix(clean, "rule-providers/")) {
			return nil
		}
		raw := readLocal(base, clean, min(budget, 4<<20))
		budget -= int64(len(raw))
		return raw
	}
}

func flClash(base string) profile {
	// This manifest describes the accepted configuration. A config.yaml in
	// the same folder can refer to an older or unselected subscription.
	data := readLocal(base, "accepted.json", 1<<20)
	if data == nil {
		return profile{}
	}
	var manifest struct {
		Body struct {
			Generation string
			Len        int
			SHA256     string
		}
		Selection map[string]string
	}
	if json.Unmarshal(data, &manifest) != nil {
		return profile{}
	}
	gen := manifest.Body.Generation
	if gen == "" || len(gen) > 120 || strings.ContainsAny(gen, `/\:`) || strings.Contains(gen, "..") {
		return profile{}
	}
	body := readLocal(base, filepath.Join("accepted", gen+".body"), 4<<20)
	hash := sha256.Sum256(body)
	if len(body) == 0 || len(body) != manifest.Body.Len || !strings.EqualFold(hex.EncodeToString(hash[:]), manifest.Body.SHA256) {
		return profile{}
	}
	return yamlProfile(body, manifest.Selection, providerFiles(base))
}

func environment() signals {
	s := signals{proxy: os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != ""}
	s.uncertain = s.proxy
	return s
}
