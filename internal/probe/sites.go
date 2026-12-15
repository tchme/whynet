package probe

import (
	"context"
	"maps"
	"strconv"
	"sync"
	"time"
)

// SiteCheck is one site of the popular sites check. Check is nil when it was not finished.
type SiteCheck struct {
	Host  string  `json:"host"`
	Zone  string  `json:"zone"`
	Check *Result `json:"check"`
}

// SitesResult is one popular sites check: the shared local step, then every site.
type SitesResult struct {
	Result
	Sites []SiteCheck `json:"sites"`
}

// RunSites checks every site of env.Markers.Popular with the same steps as Run, except the browser
// and the content servers. The local step asks about this computer, not about a site, so it runs
// once; each site gets its copy plus its own hosts-file and zapret-list facts. A site the context
// stopped midway is left unfinished (Check nil): its timeouts would be ours, not the network's.
// onSite (may be nil) sees each site as it ends.
func RunSites(ctx context.Context, env Env, onSite func(SiteCheck)) *SitesResult {
	var shared Local
	local := env.Local
	p := &prober{ctx: ctx, env: env,
		res: &Result{Started: time.Now(), Mask: map[string]string{}}}
	p.env.Local = func(ctx context.Context, _ string, m Markers) Local {
		shared = local(ctx, "", m)
		return shared
	}
	p.step("local", func(s *Step) {
		p.local(s)
		delete(s.Facts, "local.hosts_entry") // both are about a site
		delete(s.Facts, "local.dpi_listed")
	})

	env.Local = func(_ context.Context, host string, _ Markers) Local { return shared.forHost(host) }
	env.Browser, env.NoContent, env.BrowserAlways = nil, true, false
	// A row's HTTP/3 attempt would add a process per site and, where QUIC is dropped, more than double the time;
	// turning it on needs tcp_cut_h3_ok in siteCut (rules/sites.go), or such a site drops out of sites_cut.
	env.QUIC = nil
	res := &SitesResult{Result: *p.res, Sites: make([]SiteCheck, len(env.Markers.Popular))}
	for i, s := range env.Markers.Popular {
		res.Sites[i] = SiteCheck{Host: s.Host, Zone: s.Zone}
	}

	var mu sync.Mutex // guards res.Mask and the callback
	var wg sync.WaitGroup
	sem := make(chan struct{}, parallel)
	for i := range res.Sites {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			defer func() { _ = recover() }() // a panic leaves the site unfinished
			if ctx.Err() != nil {
				return
			}
			// shortcut: one try per site, re-check the failed ones once if a lossy line gives false rows.
			r, err := Run(ctx, env, res.Sites[i].Host, nil)
			if err != nil || ctx.Err() != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			res.Sites[i].Check = r
			maps.Copy(res.Mask, r.Mask)
			if onSite != nil {
				onSite(res.Sites[i])
			}
		}()
	}
	wg.Wait()
	return res
}

// forHost is the local step's answer for one site: the shared facts plus what only this site's
// name decides (the hosts file, zapret's domain lists). Evidence holds only those per-site parts;
// the adapters and processes stay once, in the shared step.
func (l Local) forHost(host string) Local {
	out := Local{Facts: maps.Clone(l.Facts), Evidence: map[string]any{}, DPILists: l.DPILists}
	if out.Facts == nil {
		out.Facts = map[string]string{}
	}
	if l.Hosts != "" {
		lines := hostsLines(l.Hosts, host)
		out.Facts["local.hosts_entry"] = strconv.FormatBool(len(lines) > 0)
		if len(lines) > 0 {
			out.Evidence["hosts_lines"] = lines
		}
	}
	if l.DPILists != nil {
		verdict, in := hostListed(l.DPILists, host)
		out.Facts["local.dpi_listed"] = verdict
		if len(in) > 0 {
			out.Evidence["listed_in"] = in
		}
	}
	return out
}
