package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/internal/report"
)

func siteFixture(stalled bool) *probe.Result {
	br := probe.BrowserResult{Status: "ok", MainResponse: true, DomMs: 312, LoadMs: 517, Requests: 21}
	content := probe.Step{ID: "res", Status: "ok", Facts: map[string]string{"res.checked": "2"}}
	if stalled {
		br.DomMs, br.LoadMs, br.Failed = 0, 0, 1
		br.Title = "private-title"
		content.Status = "warn"
		content.Facts["res.stall"] = "true"
		content.Facts["res.stall_hosts"] = "example.com"
		content.Evidence = map[string]any{"hosts": []*probe.HostCheck{
			{Host: "example.com", Sample: "https://example.com/old.js?private=old-query", Result: "stall", Bytes: 20810, Kinds: []string{"script"}},
		}}
	}
	return &probe.Result{Input: "https://example.com/a?token=private-input#fragment", Host: "example.com",
		Started: time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC), Steps: []probe.Step{
			{ID: "local", Status: "ok", Facts: map[string]string{"local.net": "ok"}},
			{ID: "dns", Status: "ok", Ms: 24}, {ID: "tcp", Status: "ok", Ms: 0},
			{ID: "tls", Status: "ok", Ms: 150, Facts: map[string]string{"tls.status": "ok"}},
			{ID: "http", Status: "ok", Ms: 204, Facts: map[string]string{"http.status": "200", "http.class": "2xx"}},
			{ID: "browser", Status: "ok", Facts: map[string]string{"br.status": "ok"}, Evidence: map[string]any{"browser": br}},
			content, {ID: "quic", Status: "skip"},
		}}
}

func TestRepeatSite(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.RepeatSiteCheck(); err == nil || a.running {
		t.Fatal("empty repeat")
	}
	first := siteFixture(true)
	if got := a.finishSite(first); got.Compare != nil || got.Verdict.ID != "content_stall" {
		t.Fatal(got)
	}
	next := siteFixture(false)
	next.Started = first.Started.Add(time.Minute)
	v, err := a.repeatSite(func(input string) (*probe.Result, error) {
		if input != first.Input || !a.running {
			t.Fatal("wrong repeat target or ownership")
		}
		if _, err := a.RepeatSiteCheck(); err == nil {
			t.Fatal("parallel repeat")
		}
		return next, nil
	})
	if err != nil || v.Compare == nil || v.Verdict.ID != "all_ok" || a.running {
		t.Fatalf("repeat %+v %v", v, err)
	}
	if v.CompareNote != a.t.UI["compare_variable"] {
		t.Errorf("missing change in load outcome: %s", v.CompareNote)
	}
	md, err := a.Report("site", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range v.Compare {
		if row[0] == "" || !strings.Contains(md, "| "+strings.Join(row[:], " | ")+" |") {
			t.Errorf("missing row: %+v", row)
		}
	}
	for _, part := range []string{"20810", "517 мс", "<1 мс", "1 / 21", "0 / 21", a.t.UI["compare_unfinished"], a.t.UI["compare_not_seen"], `"previous":`, a.t.Diagnoses["content_stall"].Title} {
		if !strings.Contains(md, part) {
			t.Errorf("comparison lacks %q", part)
		}
	}
	for _, part := range []string{"private-input", "old-query", "private-title", "fragment", "old.js"} {
		if strings.Contains(md, part) {
			t.Errorf("masked report contains %q", part)
		}
	}
	raw, err := a.Report("site", false)
	if err != nil || !strings.Contains(raw, "private-input") || strings.Contains(raw, "old-query") {
		t.Fatal("unexpected raw report")
	}
	failure := errors.New("fixture")
	if _, err := a.repeatSite(func(string) (*probe.Result, error) { return nil, failure }); !errors.Is(err, failure) || a.running {
		t.Fatal(err)
	}
	if after, _ := a.Report("site", true); after != md {
		t.Fatal("failed repeat lost the preceding pair")
	}
	_, err = a.repeatSite(func(string) (*probe.Result, error) { return siteFixture(true), nil })
	if err != nil || a.prevSite.Started != next.Started || a.prevSite.StallBytes != 0 {
		t.Fatal("third run must compare against second")
	}
	a.finishSite(siteFixture(false))
	if out, _ := a.Report("site", true); a.prevSite != nil || strings.Contains(out, `"previous":`) {
		t.Fatal("plain check reused comparison")
	}
}

func TestSiteComparisonMissingAndDifferentModes(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	x := report.SiteSummary{Started: time.Now(), Stages: map[string]report.SiteTiming{"dns": {Status: "fail", Ms: 5}, "tcp": {Status: "skip"}, "tls": {Status: "error"}}, Visible: true, Browser: true}
	y := report.SiteSummary{Started: x.Started.Add(24 * time.Hour), Stages: map[string]report.SiteTiming{"dns": {Status: "ok", Ms: 40}, "tcp": {Status: "ok", Ms: 31}, "tls": {Status: "warn", Ms: 54}}, Browser: true, Load: 511}
	c := report.CompareSite(x, y, a.t)
	if c.Note != a.t.UI["compare_modes"] {
		t.Fatal(c.Note)
	}
	rows := map[string]report.SiteRow{}
	for _, r := range c.Rows {
		rows[r.Label] = r
	}
	for k, want := range map[string]string{"dns": a.t.UI["compare_failed"], "tcp": "—", "tls": a.t.Results["error"], "load": "—", "time": x.Started.Format("02.01.2006 15:04:05")} {
		if got := rows[a.t.UI["compare_"+k]].Before; got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}
