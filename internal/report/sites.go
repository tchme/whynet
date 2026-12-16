package report

import (
	"fmt"
	"maps"
	"strings"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

// SitesFileName is a file name for the popular sites report, safe on Windows.
func SitesFileName(res *probe.SitesResult) string {
	return fmt.Sprintf("whynet-sites-%s.md", res.Started.Format("2006-01-02-150405"))
}

// SitesMarkdown renders the popular sites check's AI report: the overall verdict, one row per site,
// the shared steps and the raw data of every site. sites holds each finished site's own verdict.
func SitesMarkdown(res *probe.SitesResult, v rules.Verdict, sites map[string]rules.Verdict, t *locales.Texts, hide bool) string {
	facts := res.Facts()
	d := t.SitesDiagnoses[v.ID]
	r, s := t.Report, t.Sites
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("# %s\n\n", s["report_title"])
	w("> **%s** %s\n\n", r["ai_label"], s["ai_prompt"])
	w("## %s\n\n", r["summary"])
	w("- %s: %s\n", r["time"], res.Started.Format("2006-01-02 15:04:05 -07:00"))
	w("- %s: **%s** (%s). %s\n", r["verdict"], d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, facts))
	w("- %s: %s\n", t.UI["rules_name"], ruleLabel(t, v.Revision))
	w("- %s: %s\n", r["advice"], locales.Fill(d.Advice, facts))
	// The zapret lists are looked up per site: the line in the summary points to the table.
	env := maps.Clone(facts)
	env["local.dpi_listed"], env["tcp.dpi_ipset"] = s["per_site"], s["per_site"]
	writeEnv(w, t, res.Steps, env, hide)
	if hide {
		w("- %s\n", r["privacy_site_urls"])
	}
	writeSteps(w, t, res.Steps)

	w("\n## %s\n\n%s\n|---|---|---|---|---|---|---|\n", s["list"], s["cols"])
	for _, c := range res.Sites {
		if c.Check == nil {
			w("| %s | %s | — | — | — | — | — |\n", cell(c.Host), s["not_checked"])
			continue
		}
		f := c.Check.Facts()
		id := sites[c.Host].ID
		zapret := "—"
		if f["local.dpi_listed"] != "" || f["tcp.dpi_ipset"] != "" {
			zapret = orDash(f["local.dpi_listed"]) + " / " + orDash(f["tcp.dpi_ipset"])
		}
		w("| %s | %s (`%s`) | %s / %s / %s | %s | %s / %s | %s | %s |\n", cell(c.Host), cell(t.Diagnoses[id].Title), id,
			orDash(f["dns.system"]), orDash(f["dns.doh"]), orDash(f["dns.match"]), orDash(f["tcp.status"]),
			orDash(f["tls.status"]), orDash(f["tls.control"]), orDash(f["http.status"]), zapret)
	}

	return finishReport(b.String(), r, map[string]any{"verdict": v, "sites": sites, "check": res}, hide, res.Mask)
}
