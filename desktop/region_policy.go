package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"shifrus/internal/geo"
	"shifrus/internal/routes"
)

// A site is retained in memory only for a running, site-checked session.
// It is never part of state snapshots, provider requests or a log message.
type regionPolicy struct {
	Zone        string `json:"zone,omitempty"`
	Site        string `json:"site,omitempty"`
	Expected    string `json:"expected,omitempty"`
	ServiceOnly bool   `json:"serviceOnly,omitempty"`
	browser     string
}

type regionRequest struct {
	BrowserID string `json:"browserId"`
	regionPolicy
}

func (p regionPolicy) valid(action string) bool {
	if p.Zone != "" {
		return action == "launch" && p.Site == "" && !p.ServiceOnly && p.Expected == "" &&
			(p.Zone == "UTC" || strings.Contains(p.Zone, "/")) && p.Zone == strings.TrimSpace(p.Zone) && geo.ValidateTimezone(p.Zone) == nil
	}
	if p.Site != "" {
		if !routes.ValidDomain(p.Site) || p.ServiceOnly {
			return false
		}
		if action != "routes" {
			return p.Expected == "direct" || p.Expected == "proxy"
		}
	}
	if p.Site == "" && p.Expected == "service" {
		return action == "launch" && !p.ServiceOnly
	}
	if p.Site == "" && p.Expected != "" {
		return (action == "preview" || action == "launch") && !p.ServiceOnly && (p.Expected == "proxy" || p.Expected == "direct")
	}
	// Unlike a local route report, a launch can contact a provider. Require
	// a zone, an explicitly checked route, or the service-only choice.
	return p.Expected == "" && (action != "routes" || !p.ServiceOnly) && (action != "launch" || p.ServiceOnly)
}

var checkingConfig sync.Mutex

func (p regionPolicy) check(candidates ...string) routes.Report {
	checkingConfig.Lock()
	defer checkingConfig.Unlock()
	me, _ := os.Executable()
	if len(candidates) == 0 {
		return routes.Check(p.Site, p.browser, me, geo.Providers())
	}
	return routes.CheckBrowsers(p.Site, candidates, me, geo.Providers())
}
func (p regionPolicy) warning(report routes.Report) string {
	if report.Status == "blocked" {
		return "blocked"
	}
	if p.Site != "" {
		if report.Status != "match" {
			return report.Status
		}
		if report.Target != p.Expected {
			return "changed"
		}
	} else if report.Status != "service" && !p.ServiceOnly {
		return report.Status
	} else if p.Expected == "service" {
		if report.Target != "" || report.Split {
			return "changed"
		}
	} else if p.Expected != "" && report.Target != p.Expected {
		return "changed"
	}
	return ""
}

func (a *appState) lookupRegion(ctx context.Context, p regionPolicy) (geo.Info, string, error) {
	if err := ctx.Err(); err != nil {
		return geo.Info{}, "", err
	}
	if p.Zone != "" {
		if !p.valid("launch") {
			return geo.Info{}, "", errors.New("invalid zone")
		}
		return geo.Info{Timezone: p.Zone, UpdatedAt: time.Now().UTC()}, "", nil
	}
	if a.fetchGeo != nil {
		info, err := a.fetchGeo(ctx)
		return info, "", err
	}
	report := p.check()
	if reason := p.warning(report); reason != "" {
		return geo.Info{}, reason, errors.New("route unavailable")
	}
	var provider string
	info, err := geo.FetchAllowed(ctx, func(name string) bool {
		if provider != "" {
			report = p.check()
		}
		if p.warning(report) != "" || !report.Allowed(name) {
			return false
		}
		provider = name
		return true
	})
	if err == nil && !p.ServiceOnly {
		after := p.check()
		if p.warning(after) != "" || !report.SamePath(after, provider) {
			return geo.Info{}, "changed", errors.New("route changed during lookup")
		}
	}
	return info, p.warning(report), err
}

func (a *appState) regionHandler(ctx context.Context, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", 405)
			return
		}
		var q regionRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		err := d.Decode(&q)
		q.Site = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(q.Site), "."))
		if err != nil || d.Decode(new(any)) != io.EOF || !q.valid(action) {
			writeJSON(w, 400, a.snapshot())
			return
		}
		if q.BrowserID != "" {
			b, found := a.findBrowser(q.BrowserID)
			if !found {
				writeJSON(w, 400, a.snapshot())
				return
			}
			q.browser = b.Path
		}
		switch action {
		case "routes":
			var candidates []string
			if q.browser == "" && q.Site != "" {
				a.mu.RLock()
				for _, candidate := range a.browsers {
					candidates = append(candidates, candidate.Path)
				}
				a.mu.RUnlock()
			}
			report := q.check(candidates...)
			writeJSON(w, 200, struct {
				routes.Report
				TrackerCount int `json:"trackerCount"`
			}{report, trackerCount()})
			return
		case "preview":
			a.opMu.Lock()
			defer a.opMu.Unlock()
			if a.snapshot().RunningBrowserID != "" {
				writeJSON(w, 409, a.snapshot())
				return
			}
			// A local route report, a selected browser or an empty request
			// alone never authorizes a one-off external location lookup.
			if (!q.ServiceOnly && q.Site == "") || r.Header.Get("Origin") != "http://"+r.Host ||
				r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
				writeJSON(w, 400, a.snapshot())
				return
			}
			a.geoMu.Lock()
			if r.Context().Err() == nil {
				_ = a.fetchRegion(r.Context(), false, q.regionPolicy)
			}
			a.geoMu.Unlock()
		case "launch":
			// Cancellation of the HTTP request can stop the initial lookup,
			// but completing this response must not end the browser session.
			lookupCtx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			if q.BrowserID == "" || ctx.Err() != nil || lookupCtx.Err() != nil ||
				a.launchRegion(ctx, lookupCtx, q.BrowserID, q.regionPolicy) != nil {
				writeJSON(w, 400, a.snapshot())
				return
			}
		}
		writeJSON(w, 200, a.snapshot())
	}
}
