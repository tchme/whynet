package rules_test

import (
	"fmt"
	"strconv"
	"testing"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestSitesPartialCounts(t *testing.T) {
	site, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	sites, err := rules.LoadSites()
	if err != nil {
		t.Fatal(err)
	}

	// Only the last site can fail. The gap after the successes is unmeasured.
	// In particular, a 429 is an answer, while a cancelled check has no verdict.
	for _, tc := range []struct {
		name     string
		opened   int
		last     map[string]string
		answered int
	}{
		{"none finished", 0, nil, 0},
		{"one missing", 11, nil, 11},
		{"one timeout and gaps", 3, siteSilent, 3},
		{"one HTTP 429 and gaps", 3, siteTooMany, 4},
		{"only a timeout", 0, siteSilent, 0},
		{"only a DNS failure", 0, siteDNSDown, 0},
		{"only an offline result", 0, siteNoNet, 0},
		{"only a failed proxy path", 0, siteFakeDead, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &probe.SitesResult{}
			for i := range 12 {
				row := probe.SiteCheck{Host: fmt.Sprintf("s%d.test", i), Zone: "ru"}
				if i%2 == 1 {
					row.Zone = "world"
				}
				var facts map[string]string
				if i < tc.opened {
					facts = siteOpens
				} else if i == 11 {
					facts = tc.last
				}
				if facts != nil {
					row.Check = &probe.Result{Host: row.Host, Steps: []probe.Step{{ID: "site", Facts: facts}}}
				}
				res.Sites = append(res.Sites, row)
			}

			v, per := rules.JudgeSites(site, sites, res)
			f := res.Facts()
			if v.ID != "sites_partial" || f["sites.incomplete"] != "true" {
				t.Fatalf("unfinished list: verdict %s, facts %v", v.ID, f)
			}
			failed, host := 0, ""
			if tc.last != nil {
				failed, host = 1, "s11.test"
			}
			if len(per) != tc.opened+failed {
				t.Errorf("got %d site verdicts, want %d", len(per), tc.opened+failed)
			}
			for key, want := range map[string]int{
				"sites.total": 12, "sites.checked": tc.opened + failed, "sites.ok": tc.opened,
				"sites.answered": tc.answered, "sites.failed": failed,
			} {
				if f[key] != strconv.Itoa(want) {
					t.Errorf("%s = %q, want %d", key, f[key], want)
				}
			}
			if f["sites.failed_hosts"] != host {
				t.Errorf("failed hosts = %q, want %q", f["sites.failed_hosts"], host)
			}
			for _, row := range res.Sites {
				if _, ok := per[row.Host]; ok != (row.Check != nil) {
					t.Errorf("%s: verdict present = %t, checked = %t", row.Host, ok, row.Check != nil)
				}
			}
		})
	}
}
