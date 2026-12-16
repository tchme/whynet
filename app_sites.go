package main

import (
	"context"
	"errors"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

// The popular sites check in the window (docs/architecture.md): one click checks the built-in
// list, one row per site, one overall conclusion; a click on a row runs the ordinary site check.

// SiteRowView is one site of the list. Tone is ok, warn or bad; "" means not finished.
type SiteRowView struct {
	Host string `json:"host"`
	Zone string `json:"zone"`
	Text string `json:"text"`
	Tone string `json:"tone"`
}

// SitesView is a finished (or stopped) popular sites check as the window shows it.
type SitesView struct {
	Verdict VerdictView   `json:"verdict"`
	Rows    []SiteRowView `json:"rows"`
	Note    string        `json:"note,omitempty"` // what the person's own setup changes (a system proxy: the checks go around it)
}

// sitesTones colour the overall verdicts; anything not listed is "bad".
var sitesTones = map[string]string{
	"sites_ok": "ok", "sites_partial": "warn", "sites_one": "warn", "sites_some": "warn", "sites_vpn_path": "warn",
	"sites_clock": "warn", "sites_dns_down": "warn", "unknown": "warn",
}

// CheckSites checks every site of the built-in list, sending each finished site as a "site-row"
// event. StopSites ends it early: the sites finished so far are still judged.
func (a *App) CheckSites() (*SitesView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	a.mu.Lock()
	a.sitesCancel = cancel
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.sitesCancel = nil
		a.mu.Unlock()
	}()

	res := probe.RunSites(ctx, probe.DefaultEnv(a.markers), func(c probe.SiteCheck) {
		runtime.EventsEmit(a.ctx, "site-row", a.siteRow(c, ""))
	})
	v, per := rules.JudgeSites(a.diagnoses.Site, a.diagnoses.Sites, res)
	a.mu.Lock()
	a.lastSites, a.sitesVerdict, a.sitesVerdicts = res, v, per
	a.mu.Unlock()
	return a.sitesView(res, v), nil
}

// StopSites ends a running popular sites check.
func (a *App) StopSites() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sitesCancel != nil {
		a.sitesCancel()
	}
}

// siteRows is the list before the check: every site waiting.
func (a *App) siteRows() []SiteRowView {
	rows := make([]SiteRowView, len(a.markers.Popular))
	for i, s := range a.markers.Popular {
		rows[i] = SiteRowView{Host: s.Host, Zone: s.Zone}
	}
	return rows
}

// siteRow words one site by the ordinary site rules, in the few words of the list.
func (a *App) siteRow(c probe.SiteCheck, id string) SiteRowView {
	tx := a.texts()
	row := SiteRowView{Host: c.Host, Zone: c.Zone}
	if c.Check == nil {
		row.Text = tx.Sites["not_checked"]
		return row
	}
	if id == "" { // A progress row has no saved verdict yet.
		id = rules.Match(a.diagnoses.Site, c.Check.Facts()).ID
	}
	row.Text, row.Tone = tx.SiteRow(id), tones[id]
	switch {
	case id == "http_reached":
		row.Tone = "ok" // "warn" in the site check because the page's content was not looked at; here nothing is
	case row.Tone == "":
		row.Tone = "bad"
	}
	return row
}

func (a *App) sitesView(res *probe.SitesResult, v rules.Verdict) *SitesView {
	tx := a.texts()
	facts := res.Facts()
	d := tx.SitesDiagnoses[v.ID]
	tone := sitesTones[v.ID]
	if tone == "" {
		tone = "bad"
	}
	view := &SitesView{Verdict: VerdictView{
		ID: v.ID, Title: d.Title, Tone: tone, Confidence: tx.Confidence[v.Confidence],
		Explain: locales.Fill(d.Explain, facts), Advice: locales.Fill(d.Advice, facts),
	}}
	for _, c := range res.Sites {
		view.Rows = append(view.Rows, a.siteRow(c, a.sitesVerdicts[c.Host].ID))
	}
	if len(res.Steps) > 0 {
		view.Note = tx.Note(res.Steps[0].Facts, true)
	}
	return view
}
