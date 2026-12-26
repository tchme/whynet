package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/health"
	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestArchiveAllFormats(t *testing.T) {
	now := time.Now()
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		site := probe.Result{Input: "https://example.com/page?q=private#item", Host: "example.com", Started: now, Steps: []probe.Step{{ID: "dns", Status: "ok", Ms: 80}}}
		verdict := func(id string) rules.Verdict { return rules.Verdict{ID: id, Confidence: "likely"} }
		samples := map[string]string{
			"site":    Markdown(&site, verdict("all_ok"), tx, true),
			"sites":   SitesMarkdown(&probe.SitesResult{Result: site}, verdict("sites_ok"), map[string]rules.Verdict{"example.com": verdict("all_ok")}, tx, true),
			"app":     AppMarkdown(&probe.AppResult{Result: site, Exe: "steam.exe", Activity: &probe.AppActivity{Library: &probe.LibrarySummary{}}}, verdict("app_ok"), tx, true),
			"live":    LiveMarkdown(&live.Result{Started: now, Seconds: 10, Links: []live.LinkStats{{Link: live.Link{ID: "router"}, Sent: 10}}}, verdict("live_stable"), tx, true, nil),
			"load":    LoadMarkdown(&live.LoadResult{Started: now, Budget: 16, Phases: []live.LoadPhase{{Name: "idle", State: "ok"}}}, verdict("load_close"), tx, true),
			"health":  HealthMarkdown(&health.Result{Started: now, Steps: site.Steps}, []rules.Rule{{ID: "health_no_link", Kind: "problem"}}, nil, nil, nil, tx, true),
			"monitor": ToolMarkdown(&inspect.Result{Kind: "monitor", Started: now, Monitor: &live.Monitoring{Minutes: 60, Started: now}, Service: &inspect.ServiceWatch{Host: "steamcommunity.com", Success: 4}}, verdict("watch_quiet"), tx, true),
			"journal": ToolMarkdown(&inspect.Result{Kind: "journal", Started: now, Journal: &inspect.Journal{Hours: 24}}, verdict("log_quiet"), tx, true),
			"series":  ToolMarkdown(&inspect.Result{Kind: "series", Started: now, Series: &inspect.Series{Host: "example.com", Requested: 20}}, verdict("series_ok"), tx, true),
		}
		for kind, s := range samples {
			t.Run(lang+"/"+kind, func(t *testing.T) {
				raw := "\ufeff" + strings.ReplaceAll(s, "\n", "\r\n")
				a, err := ParseArchive([]byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				v := ArchiveTable([2]*Archive{nil, a}, tx)
				c := v.Cards[1]
				if v.Table == nil || len(v.Table.Columns) != 2 || c.Repeat == nil || c.Repeat.Kind != kind || c.Verdict == "" || c.Title == "" || strings.Contains(c.Preview, "````json") {
					t.Fatalf("invalid presentation %s: %q, %q, %+v", kind, c.Title, c.Verdict, c.Repeat)
				}
				switch kind {
				case "site":
					if c.Repeat.Target != "https://example.com/page" {
						t.Fatal(c.Repeat)
					}
				case "app":
					if !c.Repeat.Library || c.Repeat.Target != "steam.exe" {
						t.Fatal(c.Repeat)
					}
				case "monitor":
					if c.Repeat.Amount != 60 || c.Repeat.Target != "steamcommunity.com" {
						t.Fatal(c.Repeat)
					}
				case "health":
					if len(c.Issues) != 1 {
						t.Fatal(c.Issues)
					}
				}
			})
		}
	}
}

func TestArchiveDeltasAndBadFiles(t *testing.T) {
	tx, _ := locales.Load("ru")
	site := probe.Result{Started: time.Now(), Input: "example.com", Host: "example.com", Steps: []probe.Step{{ID: "dns", Status: "ok"}, {ID: "tcp", Status: "fail"}}}
	s := Markdown(&site, rules.Verdict{ID: "unknown"}, tx, true)
	a, err := ParseArchive([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	site.Steps = []probe.Step{{ID: "dns", Status: "warn"}, {ID: "tcp", Status: "ok"}}
	b, err := ParseArchive([]byte(Markdown(&site, rules.Verdict{ID: "unknown"}, tx, true)))
	if err != nil {
		t.Fatal(err)
	}
	v := ArchiveTable([2]*Archive{a, b}, tx)
	if len(v.Added) != 1 || len(v.Missing) != 1 || len(v.Table.Rows) != 2 || len(v.Table.Rows[0]) != 3 {
		t.Fatal(v)
	}
	b.repeat.Target = "other.com"
	if q := ArchiveTable([2]*Archive{a, b}, tx); q.Table != nil || len(q.Added) > 0 || q.Note != tx.Tools["archive_different"] {
		t.Fatal(q)
	}
	for _, bad := range []string{"", "# WhyNet\nhello", s + "extra footer", strings.Replace(s, tx.Report["footer"], "not whynet", 1), strings.Replace(s, `"started"`, `"no"`, 1), strings.Replace(s, `"steps": [`, `"steps": [`+strings.Repeat("{},", 140), 1), strings.Repeat("x", MaxArchiveSize+1)} {
		if _, err := ParseArchive([]byte(bad)); err == nil {
			t.Fatalf("expected rejection len=%d", len(bad))
		}
	}
	if got := siteRepeat("example.com/return?next=https://example.org/", "example.com"); got != "https://example.com/return" {
		t.Errorf("repeat without redirect parameters: %q", got)
	}
	for _, raw := range []string{"file:///path", "https://user:pass@example.com/", "https://other.com/", "javascript:window.close()", "https://example.com:123/"} {
		if siteRepeat(raw, "example.com") != "" {
			t.Fatal(raw)
		}
	}
}

func TestArchiveOldVerdictAndCanonicalSubject(t *testing.T) {
	tx, _ := locales.Load("en")
	when := time.Now()
	page := func(raw string) *Archive {
		site := probe.Result{Started: when, Host: "example.com", Input: raw, Steps: []probe.Step{{ID: "http", Status: "ok", Facts: map[string]string{"http.status": "204"}}}}
		md := Markdown(&site, rules.Verdict{ID: "retired_rule"}, tx, false)
		a, err := ParseArchive([]byte(md))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	old, next := page("EXAMPLE.COM/"), page("https://example.com?token=drop")
	v := ArchiveTable([2]*Archive{old, next}, tx)
	if v.Table == nil || len(v.Table.Rows) != 2 || v.Table.Rows[1][1] != "204" || v.Cards[0].Verdict != tx.Tools["archive_legacy"] || strings.Contains(v.Cards[1].Repeat.Target, "token") {
		t.Fatal(v)
	}
	other := page("https://example.com/other")
	if ArchiveTable([2]*Archive{old, other}, tx).Table != nil {
		t.Fatal("different path")
	}
	if page("https://bob:pass@example.com/").repeat != nil {
		t.Fatal("accepted credentials")
	}
}

func TestArchiveIssuesMatchMeasurements(t *testing.T) {
	tx, err := locales.Load("en")
	if err != nil {
		t.Fatal(err)
	}
	res := &probe.AppResult{Result: probe.Result{Started: time.Now()}, Exe: "voice.exe"}
	card := func(verdict string) *Archive {
		a, err := ParseArchive([]byte(AppMarkdown(res, rules.Verdict{ID: verdict}, tx, true)))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	before := card("app_ok")
	healthy := card("app_udp_ok")
	if v := ArchiveTable([2]*Archive{before, healthy}, tx); len(v.Added) != 0 {
		t.Errorf("healthy UDP listed as a new problem: %v", v.Added)
	}
	res.Steps = []probe.Step{{ID: "check", Status: "error"}}
	if v := ArchiveTable([2]*Archive{before, card("app_ok")}, tx); len(v.Added) != 1 || !strings.Contains(v.Added[0], tx.Tools["archive_error"]) {
		t.Errorf("missing measurement failure: %v", v.Added)
	}
}
