package report

import (
	"fmt"
	"strconv"
	"strings"

	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

type LoadView struct {
	NextBudget int       `json:"next_budget,omitempty"`
	Title      string    `json:"title"`
	Explain    string    `json:"explain"`
	Advice     string    `json:"advice"`
	Note       string    `json:"note"`
	Columns    []string  `json:"columns"`
	Rows       []LoadRow `json:"rows"`
}

type LoadRow struct {
	Name    string   `json:"name"`
	Info    string   `json:"info"`
	Pings   []string `json:"pings"`
	Warning bool     `json:"warning"`
}

func LoadTable(res *live.LoadResult, v rules.Verdict, t *locales.Texts) *LoadView {
	w := t.Live
	d := t.LoadDiagnoses[v.ID]
	out := &LoadView{Title: d.Title, Explain: d.Explain, Advice: d.Advice, Note: w["load_note"]}
	// Only a short, otherwise successful transfer can justify a larger test.
	// The UI still needs a separate, explicit action to start it.
	if v.ID == "load_partial" && (res.Budget == 16 || res.Budget == 64) && canExtendTransfer(res) {
		out.NextBudget = res.Budget * 4
	}
	if res.VPN {
		out.Note += " " + w["load_vpn"]
	}
	ids := []string{live.Router, live.CtlRU, live.CtlWorld}
	for _, id := range ids {
		title := LinkName(t, live.Link{ID: id, Kind: res.RouterKind})
		if id != live.Router {
			title += " · " + live.Controls[id].String()
		}
		out.Columns = append(out.Columns, title)
	}
	for i, phase := range res.Phases {
		row := LoadRow{Name: w["load_"+phase.Name], Warning: phase.State != "ok"}
		if i > 0 {
			row.Info = locales.Fill(w["load_data"], map[string]string{
				"mib":     t.Decimal(fmt.Sprintf("%.2f", float64(phase.Bytes)/(1<<20))),
				"seconds": t.Decimal(fmt.Sprintf("%.1f", float64(phase.ActiveMs)/1000)),
			})
			if row.Warning {
				row.Info += " · " + w["load_"+phase.State]
			}
			if phase.Status != 0 {
				row.Info += " · HTTP " + strconv.Itoa(phase.Status)
			}
		}
		for _, id := range ids {
			p, base := phase.Pings[id], res.Phases[0].Pings[id]
			cell := "—"
			if p != nil && len(p.Samples) > 0 {
				if p.Median >= 0 {
					cell = t.Decimal(live.FmtMs(p.Median)) + " " + w["ms"]
				}
				if i > 0 && p.Enough() && base.Enough() && !row.Warning {
					delta := p.Median - base.Median
					if delta >= 0.1 || delta <= -0.1 {
						cell += " (" + t.Decimal(fmt.Sprintf("%+.1f", delta)) + ")"
					}
				}
				if p.Lost > 0 {
					cell += " · " + locales.Fill(w["load_lost"], map[string]string{"lost": strconv.Itoa(p.Lost), "n": strconv.Itoa(len(p.Samples))})
				}
			}
			row.Pings = append(row.Pings, cell)
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func canExtendTransfer(res *live.LoadResult) bool {
	if len(res.Phases) != 3 || res.Phases[0].State != "ok" {
		return false
	}
	for _, id := range []string{live.CtlRU, live.CtlWorld} {
		base := res.Phases[0].Pings[id]
		if !base.Enough() || base.Median < 1 {
			return false
		}
	}
	short := false
	for _, p := range res.Phases[1:] {
		switch p.State {
		case "short":
			if p.Bytes != int64(res.Budget)<<19 {
				return false
			}
			short = true
		case "ok":
		default:
			return false
		}
	}
	return short
}

func LoadFileName(res *live.LoadResult) string {
	return "whynet-load-" + res.Started.Format("2006-01-02-150405") + ".md"
}

func LoadMarkdown(res *live.LoadResult, v rules.Verdict, t *locales.Texts, hide bool) string {
	view := LoadTable(res, v, t)
	w, r := t.Live, t.Report
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> **%s** %s\n\n", w["load_title"], r["ai_label"], w["load_prompt"])
	fmt.Fprintf(&b, "## %s\n\n**%s** · %s\n\n%s\n\n%s\n\n", r["summary"], view.Title, res.Started.Format("2006-01-02 15:04:05 -07:00"), view.Explain, view.Advice)
	fmt.Fprintf(&b, "| %s | %s | %s | %s |\n|---|---|---|---|\n", w["load_phase"], view.Columns[0], view.Columns[1], view.Columns[2])
	for _, row := range view.Rows {
		s := row.Name
		if row.Info != "" {
			s += " · " + row.Info
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", cell(s), cell(row.Pings[0]), cell(row.Pings[1]), cell(row.Pings[2]))
	}
	fmt.Fprintf(&b, "\n%s\n\n%s\n", view.Note, locales.Fill(w["load_limit"], map[string]string{"n": strconv.Itoa(res.Budget)}))
	if view.NextBudget > 0 {
		fmt.Fprintf(&b, "\n%s\n", locales.Fill(w["load_next_reason"], map[string]string{"n": strconv.Itoa(view.NextBudget)}))
	}
	return finishReport(b.String(), r, map[string]any{"check": res, "verdict": v}, hide)
}
