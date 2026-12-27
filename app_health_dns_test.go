package main

import (
	"strings"
	"testing"

	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func TestDNSRepairBatchSummary(t *testing.T) {
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	first := &health.Result{Steps: []probe.Step{{ID: "health_dns", Facts: map[string]string{
		"health.dns_manual_dead": "true", "health.dns_manual_adapter": "Wired", "health.dns_manual_servers": "192.0.2.53",
	}}}}
	dns := health.Outcome{Action: health.Action{ID: "dns_source", Value: "dhcp", Adapter: "Wired", Index: 17}, OK: true}
	series := []health.DNSRun{{Index: 1, Replies: 1, Attempts: []health.NetAttempt{{State: "empty"}}}}
	middle := &health.Result{Steps: []probe.Step{
		{ID: "health_dns", Facts: map[string]string{"health.dns_manual_dead": "false"}},
		{ID: "health_dns_series", Status: "warn", Evidence: map[string]any{"resolvers": series}},
		{ID: "health_proxy", Facts: map[string]string{"health.proxy": "dead", "health.proxy_pac": "dead"}},
	}}
	last := &health.Result{Steps: []probe.Step{{ID: "health_proxy", Facts: map[string]string{"health.proxy": "off", "health.proxy_pac": "none"}}}}
	h := &healthState{res: first, finds: rules.MatchAll(rs, first.Facts())}
	current := rules.MatchAll(rs, middle.Facts())
	bt, prev := h.batch(middle, current, []health.Outcome{dns}, false, false)
	h.after, h.afterF = middle, current
	h.display = healthDisplay{batch: bt, previous: prev, mode: "fix"}

	// A later batch has different findings. Cleanup and undo have no repair count.
	next, _ := h.batch(last, nil, []health.Outcome{
		{Action: health.Action{ID: "proxy_enable", Value: "0"}, OK: true},
		{Action: health.Action{ID: "pac_set"}, OK: true},
	}, false, false)
	undo, _ := h.batch(last, nil, nil, true, false)
	cleanup, _ := (&healthState{res: last}).batch(last, nil, nil, false, false)
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			v := (&App{t: tx}).renderHealth(h)
			head := locales.Fill(tx.Health["after_head"], map[string]string{"done": "0", "total": "1"})
			fixed := locales.Fill(tx.Health["after_head"], map[string]string{"done": "2", "total": "2"})
			switched := locales.Fill(tx.Health["did_dns_dhcp"], map[string]string{"adapter": "Wired"})
			if v.Head != head || len(v.Finds) == 0 || v.Finds[0].Tag != tx.Health["tag_unconfirmed"] || v.Finds[0].Text != switched {
				t.Fatalf("unexpected DNS result: %q %+v", v.Head, v.Finds)
			}
			md := report.HealthMarkdown(first, h.finds, []report.HealthBatch{bt, next, cleanup, undo}, last, nil, tx, true)
			if strings.Count(md, head) != 1 || strings.Count(md, fixed) != 1 || !strings.Contains(md, switched) || !strings.Contains(md, tx.Health["tag_unconfirmed"]) {
				t.Fatalf("incorrect batch summaries: %q, %q", bt.FixSummary(tx), next.FixSummary(tx))
			}
			if len(v.Network) != 1 || !strings.Contains(v.Network[0].Summary, "0/1") || series[0].Replies != 1 {
				t.Fatal("DNS table must count actual answers without overwriting the original observations")
			}
		})
	}
}
