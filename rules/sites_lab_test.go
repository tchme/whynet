package rules_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"

	"whynet/internal/probe"
	"whynet/rules"
)

// Four lab sites, two per zone, through the real steps and the real rules.
func TestSitesLab(t *testing.T) {
	cert, pool := labCert(t, "a.ru", "b.ru", "c.com", "d.com")
	// The page names a content server: the popular sites check must not touch it.
	page := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script src="https://cdn.a.ru/app.js"></script>`)
	})
	cut := dpiServer(t, cert, "c.com", false)
	siteRules, markers, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	sitesRules, err := rules.LoadSites()
	if err != nil {
		t.Fatal(err)
	}
	ips := map[string]string{"a.ru": "10.0.0.1", "b.ru": "10.0.0.2", "c.com": "10.0.0.3", "d.com": "10.0.0.4"}

	// routes: address -> real server; an address left out is a black hole.
	run := func(routes map[string]string) (rules.Verdict, *probe.SitesResult) {
		l := &lab{pool: pool, routes: routes}
		env := l.env(nil, nil, nil, nil)
		env.Lookup = func(_ context.Context, host string) ([]string, error) {
			if ip, ok := ips[host]; ok {
				return []string{ip}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		env.DoH = func(_ context.Context, host string) (probe.DoHAnswer, error) {
			if ip, ok := ips[host]; ok {
				return probe.DoHAnswer{Server: "lab", IPs: []string{ip}}, nil
			}
			return probe.DoHAnswer{Server: "lab"}, probe.ErrNXDomain
		}
		env.Markers = markers
		env.QUIC = func(context.Context, string, string) probe.QUICTry {
			t.Error("the popular sites check ran an HTTP/3 attempt")
			return probe.QUICTry{}
		}
		env.Markers.Popular = []probe.PopularSite{{Host: "a.ru", Zone: "ru"}, {Host: "b.ru", Zone: "ru"}, {Host: "c.com", Zone: "world"}, {Host: "d.com", Zone: "world"}}
		res := probe.RunSites(context.Background(), env, nil)
		v, _ := rules.JudgeSites(siteRules, sitesRules, res)
		return v, res
	}
	served := map[string]string{"10.0.0.1:443": page, "10.0.0.2:443": page, "10.0.0.3:443": page, "10.0.0.4:443": page}
	with := func(kv ...string) map[string]string {
		r := map[string]string{}
		for k, v := range served {
			r[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(r, kv[i])
			} else {
				r[kv[i]] = kv[i+1]
			}
		}
		return r
	}

	v, res := run(served)
	if v.ID != "sites_ok" {
		t.Errorf("all served: verdict %s, facts %v", v.ID, res.Facts())
	}
	for _, s := range res.Sites {
		if s.Check == nil || s.Check.Facts()["res.checked"] != "0" {
			t.Errorf("%s: content servers were checked or the site is unfinished: %+v", s.Host, s.Check)
		}
	}

	v, res = run(with("10.0.0.3:443", cut))
	if f := res.Facts(); v.ID != "sites_cut" || f["sites.cut_hosts"] != "c.com" {
		t.Errorf("one name cut: verdict %s, facts %v", v.ID, f)
	}
	if v, res = run(with("10.0.0.4:443", "")); v.ID != "sites_one" {
		t.Errorf("one black hole: verdict %s, facts %v", v.ID, res.Facts())
	}
	if v, res = run(with("10.0.0.3:443", "", "10.0.0.4:443", "")); v.ID != "sites_world_down" {
		t.Errorf("both foreign sites black holes: verdict %s, facts %v", v.ID, res.Facts())
	}
	if v, res = run(map[string]string{}); v.ID != "sites_none" {
		t.Errorf("every address a black hole: verdict %s, facts %v", v.ID, res.Facts())
	}
}
