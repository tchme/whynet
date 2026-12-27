package report

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

type ToolView struct {
	Tables  []*AppTable `json:"tables,omitempty"`
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Explain string      `json:"explain"`
	Advice  string      `json:"advice"`
	Summary []string    `json:"summary"`
	Columns []string    `json:"columns"`
	Rows    [][]string  `json:"rows"`
	Note    string      `json:"note"`
}

func ToolTable(r *inspect.Result, v rules.Verdict, t *locales.Texts) *ToolView {
	w, d := t.Tools, t.ToolDiagnoses[v.ID]
	view := &ToolView{ID: v.ID, Title: d.Title, Explain: d.Explain, Advice: d.Advice, Note: w[r.Kind+"_note"]}
	add := func(key string, vars map[string]string) {
		view.Summary = append(view.Summary, locales.Fill(w[key], vars))
	}
	n := strconv.Itoa
	names := func(keys ...string) []string {
		row := make([]string, len(keys))
		for i, key := range keys {
			row[i] = w[key]
		}
		return row
	}
	switch {
	case r.Monitor != nil:
		m := r.Monitor
		view.Tables = EvidenceTables(t, r.Combined, r.Traffic, r.Service, true)
		if m.SlowCount > 0 {
			add("slow_count", map[string]string{"n": n(m.SlowCount)})
		}
		when := func(sec int) string { return m.Started.Add(time.Duration(sec) * time.Second).Format("15:04:05") }
		reach := func(p live.Reach) string {
			shots := p.Misses + p.Replies
			if shots == 0 {
				return "—"
			}
			return n(p.Replies) + "/" + n(shots)
		}
		add("monitor_sum", map[string]string{"from": when(0), "to": when(m.Seconds), "samples": n(m.Samples), "events": n(len(m.Incidents))})
		add("monitor_totals", map[string]string{"router": reach(m.Router), "ru": reach(m.RU), "world": reach(m.World), "dns": reach(m.DNS)})
		if m.Period > 0 {
			add("monitor_repeat", map[string]string{"n": n(m.Repeated), "s": n(m.Period), "type": w["kind_"+m.PeriodKind]})
		}
		if m.Gaps > 0 {
			add("monitor_gaps", map[string]string{"n": n(m.Gaps)})
		}
		if m.Truncated {
			add("monitor_cap", nil)
		}
		if m.VPN {
			view.Summary = append(view.Summary, t.Live["load_vpn"])
		}
		if r.Facts["watch.partial"] == "true" {
			add("partial", nil)
		}
		view.Columns = names("begin", "restored", "duration", "issue", "gateway", "ru", "world", "dns")
		for _, e := range m.Incidents {
			end, dur := "—", "—"
			if e.Restored != nil {
				end = when(*e.Restored)
				if !e.RecoveryGap() {
					dur = "≈ " + n(*e.Restored-e.Start) + " " + w["seconds"]
				}
			}
			view.Rows = append(view.Rows, []string{when(e.Start), end, dur, w["kind_"+e.Kind], reach(e.Router), reach(e.RU), reach(e.World), reach(e.DNS)})
		}
	case r.Journal != nil:
		j := r.Journal
		add("journal_sum", map[string]string{"n": n(len(j.Entries)), "hours": n(j.Hours), "at": r.Started.Format("02.01 15:04:05")})
		var missed []string
		for k, state := range j.Coverage {
			if state != "ok" {
				missed = append(missed, w["source_"+k]+" · "+w["log_"+state])
			}
		}
		if len(missed) > 0 {
			slices.Sort(missed)
			add("journal_missing", map[string]string{"list": strings.Join(missed, ", ")})
		}
		view.Columns = names("at", "source", "code", "event")
		for i := len(j.Entries) - 1; i >= 0; i-- {
			e := j.Entries[i]
			label := w["event_"+e.Kind]
			if e.AfterWake {
				label += " · " + w["near_wake"]
			}
			view.Rows = append(view.Rows, []string{e.At.Format("02.01 15:04:05"), w["source_"+e.Source], n(int(e.ID)), label})
		}
	case r.Series != nil:
		s := r.Series
		ms := func(x int64) string {
			if x <= 0 {
				return "—"
			}
			return strconv.FormatInt(x, 10) + " " + t.Report["ms"]
		}
		add("series_sum", map[string]string{"host": s.Host, "ok": n(s.Success), "n": n(len(s.Attempts)), "timeouts": n(s.Timeouts), "total": n(s.Requested)})
		add("series_times", map[string]string{"median": ms(s.MedianMs), "worst": ms(s.WorstMs)})
		type count struct{ ok, n int }
		byIP := map[string]count{}
		var order []string
		view.Columns = names("number", "addr", "outcome", "dns", "tcp", "tls", "http", "total")
		for _, a := range s.Attempts {
			if a.IP != "" {
				c := byIP[a.IP]
				if c.n == 0 {
					order = append(order, a.IP)
				}
				c.n++
				if a.Stage == "ok" {
					c.ok++
				}
				byIP[a.IP] = c
			}
			status := w["stage_"+a.Stage]
			if a.Timeout {
				status += " · " + w["timed_out"]
			}
			if a.Status != 0 {
				status += " " + n(a.Status)
			}
			view.Rows = append(view.Rows, []string{n(a.Number), orDash(a.IP), status, ms(a.DNSMs), ms(a.TCPMs), ms(a.TLSMs), ms(a.HTTPMs), ms(a.TotalMs)})
		}
		var values []string
		for _, ip := range order {
			c := byIP[ip]
			values = append(values, ip+" ("+n(c.ok)+"/"+n(c.n)+")")
		}
		if len(values) > 0 {
			add("series_ips", map[string]string{"list": strings.Join(values, ", ")})
		}
	}
	return view
}

func ToolFileName(r *inspect.Result) string {
	return "whynet-" + r.Kind + "-" + r.Started.Format("2006-01-02-150405") + ".md"
}

func ToolMarkdown(r *inspect.Result, v rules.Verdict, t *locales.Texts, hide bool) string {
	view := ToolTable(r, v, t)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> **%s** %s\n\n", t.Tools[r.Kind], t.Report["ai_label"], t.Tools["prompt"])
	fmt.Fprintf(&b, "## %s\n\n**%s** · %s · %s\n\n%s\n\n%s\n\n", t.Report["summary"], view.Title, t.Confidence[v.Confidence], r.Started.Format("2006-01-02 15:04:05 -07:00"), view.Explain, view.Advice)
	for _, line := range view.Summary {
		fmt.Fprintf(&b, "- %s\n", line)
	}
	b.WriteString("\n")
	if len(view.Rows) > 0 {
		row := func(values []string) {
			b.WriteString("|")
			for _, x := range values {
				fmt.Fprintf(&b, " %s |", cell(x))
			}
			b.WriteString("\n")
		}
		row(view.Columns)
		b.WriteString("|" + strings.Repeat("---|", len(view.Columns)) + "\n")
		for _, line := range view.Rows {
			row(line)
		}
		b.WriteString("\n")
	}
	b.WriteString(view.Note + "\n")
	writeEvidence(&b, t, r.Combined, r.Traffic, r.Service)
	return finishReport(b.String(), t.Report, map[string]any{"check": r, "verdict": v}, hide)
}
