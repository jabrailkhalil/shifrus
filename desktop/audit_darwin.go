package main

import "net/http"

// shieldParse verified both IPv4 and IPv6 records, their names and checksum.
// A hosts audit cannot prove how a particular browser resolves DNS. Never
// trigger DNS traffic to tracking domains just to display a count.
func (s *shieldService) audit(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.ContentLength != 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !s.mu.TryLock() {
		writeJSON(w, 409, map[string]string{"error": "busy"})
		return
	}
	defer s.mu.Unlock()
	f, err := s.read()
	if err != nil {
		writeJSON(w, 409, map[string]string{"error": shieldError(err)})
		return
	}
	conflicts := 0
	existing := map[string]bool{}
	for _, host := range f.view.Existing {
		existing[host] = true
	}
	for _, host := range f.view.Active {
		if existing[host] {
			conflicts++
		}
	}
	n := len(f.view.Active)
	writeJSON(w, 200, map[string]any{"source": "hosts", "active": n, "verified": n - conflicts, "conflict": conflicts})
}
