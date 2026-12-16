package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"time"

	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/internal/rulepack"
	"whynet/locales"
	"whynet/rules"
)

// runSites is the popular sites check from the console: every site of the built-in list, each row
// printed as it ends (Ctrl+C stops and judges what was finished), then the overall verdict.
func runSites(asJSON, save, hide bool) error {
	store, markers, err := rulepack.Open()
	if err != nil {
		return err
	}
	active := store.Load(time.Now())
	rs, sitesRules := active.Site, active.Sites
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	stop, cancelStop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancelStop()
	ctx, cancel := context.WithTimeout(stop, 2*time.Minute)
	defer cancel()

	res := probe.RunSites(ctx, probe.DefaultEnv(markers), func(c probe.SiteCheck) {
		if asJSON {
			return
		}
		id := rules.Match(rs, c.Check.Facts()).ID
		mark := t.Status["fail"]
		if slices.Contains([]string{"http_reached", "all_ok", "bot_check"}, id) {
			mark = t.Status["ok"]
		}
		fmt.Printf("%s %s — %s\n", mark, c.Host, t.SiteRow(id))
	})
	v, sites := rules.JudgeSites(rs, sitesRules, res)

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"verdict": v, "sites": sites, "check": res}); err != nil {
			return err
		}
	} else {
		d := t.SitesDiagnoses[v.ID]
		facts := res.Facts()
		fmt.Printf("\n%s (%s)\n%s\n→ %s\n", d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, facts), locales.Fill(d.Advice, facts))
	}
	if save {
		return saveReport(report.SitesFileName(res), report.SitesMarkdown(res, v, sites, t, hide))
	}
	return nil
}
