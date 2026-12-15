package rules_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestPopularList(t *testing.T) {
	_, m, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Popular) != 12 {
		t.Errorf("%d popular sites, want 12", len(m.Popular))
	}
	seen, zones := map[string]bool{}, map[string]bool{}
	for _, s := range m.Popular {
		if h, _, err := probe.Target(s.Host); err != nil || h != s.Host {
			t.Errorf("%q is not a plain host: %q, %v", s.Host, h, err)
		}
		if seen[s.Host] {
			t.Errorf("%s is listed twice", s.Host)
		}
		seen[s.Host] = true
		zones[s.Zone] = true
		if s.Zone != "ru" && s.Zone != "world" {
			t.Errorf("%s: zone %q, want ru or world", s.Host, s.Zone)
		}
	}
	if !zones["ru"] || !zones["world"] {
		t.Errorf("zones %v, want both ru and world", zones)
	}
}

// Facts of one finished site, as the real steps leave them, for each way a site can end.
var (
	siteOpens    = map[string]string{"dns.system": "ok", "dns.doh": "ok", "dns.match": "same", "tcp.status": "ok", "tls.status": "ok", "http.status": "200", "http.class": "2xx", "br.status": "off"}
	siteSilent   = map[string]string{"dns.system": "ok", "dns.doh": "ok", "dns.match": "same", "tcp.status": "timeout"}
	siteForbids  = map[string]string{"dns.system": "ok", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "ok", "http.status": "403", "http.class": "4xx"}
	siteTooMany  = map[string]string{"dns.system": "ok", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "ok", "http.status": "429", "http.class": "4xx"}
	siteCutByDPI = map[string]string{"dns.system": "ok", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "reset", "tls.control": "ok"}
	siteFakeOK   = map[string]string{"dns.system": "ok", "dns.doh": "ok", "dns.match": "fakeip", "tcp.status": "ok", "tls.status": "ok", "http.status": "200", "http.class": "2xx", "br.status": "off"}
	siteFakeDead = map[string]string{"dns.system": "ok", "dns.doh": "ok", "dns.match": "fakeip", "tcp.status": "ok", "tls.status": "timeout"}
	siteDNSDown  = map[string]string{"dns.system": "timeout", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "ok", "http.status": "200", "http.class": "2xx"}
	siteNoNet    = map[string]string{"dns.system": "timeout", "dns.doh": "unavailable"}
	siteBadClock = map[string]string{"dns.system": "ok", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "cert_expired", "local.clock": "wrong"}
)

func TestSitesMatch(t *testing.T) {
	siteRules, m, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	sitesRules, err := rules.LoadSites()
	if err != nil {
		t.Fatal(err)
	}
	// judge builds a result for the real list: by(site) gives the facts of a finished site, nil an unfinished one.
	judge := func(shared map[string]string, by func(i int, s probe.PopularSite) map[string]string) (rules.Verdict, *probe.SitesResult) {
		res := &probe.SitesResult{Result: probe.Result{Steps: []probe.Step{{ID: "local", Facts: shared}}}}
		for i, s := range m.Popular {
			c := probe.SiteCheck{Host: s.Host, Zone: s.Zone}
			if f := by(i, s); f != nil {
				c.Check = &probe.Result{Host: s.Host, Steps: []probe.Step{{ID: "site", Facts: f}}}
			}
			res.Sites = append(res.Sites, c)
		}
		v, _ := rules.JudgeSites(siteRules, sitesRules, res)
		return v, res
	}
	online := map[string]string{"local.net": "ok"}
	all := func(f map[string]string) func(int, probe.PopularSite) map[string]string {
		return func(int, probe.PopularSite) map[string]string { return f }
	}
	// except: every site opens, those at the given list positions end as f
	except := func(f map[string]string, at ...int) func(int, probe.PopularSite) map[string]string {
		return func(i int, _ probe.PopularSite) map[string]string {
			if slices.Contains(at, i) {
				return f
			}
			return siteOpens
		}
	}
	zoneOf := func(ru, world map[string]string) func(int, probe.PopularSite) map[string]string {
		return func(_ int, s probe.PopularSite) map[string]string {
			if s.Zone == "ru" {
				return ru
			}
			return world
		}
	}
	var world []int // positions of the foreign sites
	for i, s := range m.Popular {
		if s.Zone == "world" {
			world = append(world, i)
		}
	}

	cases := []struct {
		name   string
		shared map[string]string
		by     func(int, probe.PopularSite) map[string]string
		want   string
		conf   string
	}{
		{"all open", online, all(siteOpens), "sites_ok", "high"},
		{"one silent is never a block", online, except(siteSilent, 3), "sites_one", "likely"},
		{"one forbids", online, except(siteForbids, 5), "sites_one", "likely"},
		{"three silent", online, except(siteSilent, 1, 5, 9), "sites_some", "likely"},
		{"one cut", online, except(siteCutByDPI, 2), "sites_cut", "likely"},
		{"zapret running and failing", map[string]string{"local.net": "ok", "local.dpi_tool": "zapret"},
			except(map[string]string{"dns.system": "ok", "dns.doh": "ok", "tcp.status": "ok", "tls.status": "reset", "tls.control": "failed"}, 2, 6), "sites_some", "likely"},
		{"foreign sites silent, Russian open", online, zoneOf(siteOpens, siteSilent), "sites_world_down", "likely"},
		{"the same with one foreign site unfinished", online, func(i int, s probe.PopularSite) map[string]string {
			if i == world[0] {
				return nil
			}
			return zoneOf(siteOpens, siteSilent)(i, s)
		}, "sites_partial", "likely"},
		{"dead router VPN", online, zoneOf(siteOpens, siteFakeDead), "sites_vpn_path", "likely"},
		{"a fake-ip site opens, another does not", online, func(i int, s probe.PopularSite) map[string]string {
			switch {
			case i == world[0]:
				return siteFakeOK
			case s.Zone == "world":
				return siteFakeDead
			}
			return siteOpens
		}, "sites_some", "likely"},
		{"DNS dead, some sites cut", online, func(i int, _ probe.PopularSite) map[string]string {
			if i%3 == 0 {
				return siteCutByDPI
			}
			return siteDNSDown
		}, "sites_dns_down", "likely"},
		{"both DNS silent", online, all(siteNoNet), "sites_no_internet", "likely"},
		{"no route out", map[string]string{"local.net": "none"}, all(siteNoNet), "sites_no_internet", "high"},
		{"wrong clock", map[string]string{"local.net": "ok", "local.clock": "wrong"}, except(siteBadClock, 4), "sites_clock", "high"},
		{"every site silent", online, all(siteSilent), "sites_none", "likely"},
		{"nothing checked", online, all(nil), "sites_partial", "likely"},
		{"a cut and an unfinished site", online, func(i int, _ probe.PopularSite) map[string]string {
			switch i {
			case 0:
				return nil
			case 1:
				return siteCutByDPI
			}
			return siteOpens
		}, "sites_cut", "likely"},
		{"every site says too many requests", online, all(siteTooMany), "sites_some", "likely"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, res := judge(c.shared, c.by)
			if v.ID != c.want || v.Confidence != c.conf {
				t.Errorf("verdict %s/%s, want %s/%s; facts %v", v.ID, v.Confidence, c.want, c.conf, res.Steps[len(res.Steps)-1].Facts)
			}
		})
	}

	// The sites step carries the sums, and an unfinished site has no verdict of its own.
	_, res := judge(online, except(siteSilent, 3))
	sum := res.Steps[len(res.Steps)-1]
	if sum.ID != "sites" || sum.Status != "warn" || sum.Facts["sites.failed_hosts"] != m.Popular[3].Host || sum.Facts["sites.ok"] != "11" {
		t.Errorf("sites step = %+v", sum)
	}
	res = &probe.SitesResult{Sites: []probe.SiteCheck{{Host: "a.test", Zone: "ru"}}}
	if _, per := rules.JudgeSites(siteRules, sitesRules, res); len(per) != 0 {
		t.Errorf("an unfinished site got a verdict: %v", per)
	}
}

func TestSitesRulesAndTextsAgree(t *testing.T) {
	rs, err := rules.LoadSites()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, r := range rs {
		used[r.ID] = true
		if _, ok := tx.SitesDiagnoses[r.ID]; !ok {
			t.Errorf("sites rule %s has no text in ru.yaml", r.ID)
		}
	}
	placeholder := regexp.MustCompile(`\{([a-z_.]+)\}`)
	known := regexp.MustCompile(`^(host|(sites|local)\.[a-z_]+)$`)
	for id, d := range tx.SitesDiagnoses {
		if !used[id] {
			t.Errorf("sites text %s has no rule", id)
		}
		if d.Title == "" || d.Explain == "" || d.Advice == "" {
			t.Errorf("sites text %s is incomplete", id)
		}
		for _, m := range placeholder.FindAllStringSubmatch(d.Explain+d.Advice, -1) {
			if !known.MatchString(m[1]) {
				t.Errorf("sites text %s: unknown placeholder {%s}", id, m[1])
			}
		}
	}
	if last := rs[len(rs)-1]; last.ID != "unknown" || len(last.When) != 0 {
		t.Errorf("the last sites rule must be the unconditional unknown, got %+v", last)
	}
	site, _, _ := rules.Load()
	ids := map[string]bool{}
	for _, r := range site {
		ids[r.ID] = true
	}
	for k := range tx.Sites {
		if id, ok := strings.CutPrefix(k, "row_"); ok && !ids[id] {
			t.Errorf("sites text %s names no site verdict", k)
		}
	}
	if tx.Steps["sites"].Name == "" || tx.Steps["sites"].What == "" {
		t.Error("the sites step has no text")
	}
	// The site rules never fire on the sums, nor these on a site's facts.
	f := map[string]string{"sites.state": "none"}
	if got := rules.Match(site, f); got.ID != "unknown" {
		t.Errorf("site rules matched sites facts: %s", got.ID)
	}
}
