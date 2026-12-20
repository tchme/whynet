package report

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"whynet/internal/probe"
	"whynet/locales"
)

// AppTable is the same evidence in the UI, console and Markdown.
type AppTable struct {
	Title   string     `json:"title"`
	Summary []string   `json:"summary"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Note    string     `json:"note"`
	Series  [][]int64  `json:"series,omitempty"`
	Pauses  []bool     `json:"pauses,omitempty"`
}

func appClock(t *locales.Texts, s float64) string {
	return t.Decimal(fmt.Sprintf("%02d:%04.1f", int(s)/60, s-float64(int(s)/60*60)))
}

func steamTimeline(t *locales.Texts, a *probe.AppActivity) *AppTable {
	tr := a.Timeline
	lib := a.Library
	if lib != nil {
		tr = &probe.SteamTimeline{Events: lib.Events, TCPAtS: a.LibraryTCP}
	}
	if tr == nil {
		return nil
	}
	w := t.App
	v := &AppTable{Title: w["timeline"], Columns: []string{t.Tools["at"], t.Tools["event"]}, Note: w["timeline_note"]}
	type entry struct {
		at    float64
		label string
	}
	var entries []entry
	put := func(at float64, label string) { entries = append(entries, entry{at, label}) }
	say := func(key string, vars map[string]string) { v.Summary = append(v.Summary, locales.Fill(w[key], vars)) }
	seconds := func(x float64) string { return t.Decimal(fmt.Sprintf("%.1f", x)) }
	if lib != nil {
		v.Title = w["library"]
		v.Note = w["library_note"]
		if lib.Status == "failed" {
			say("library_failed", nil)
		} else {
			say("library_summary", map[string]string{"n": strconv.Itoa(lib.Games), "count": strconv.Itoa(lib.Changes)})
			if lib.Status == "partial" {
				say("library_partial", nil)
			}
			switch {
			case !lib.Selected:
				say("library_choose", nil)
			case len(lib.Events) == 0:
				say("library_quiet", nil)
			default:
				say("library_selected", nil)
			}
		}
	}
	for i, m := range a.Marks {
		if lib != nil {
			put(m.AtS, t.Tools["ev_mark"])
			continue
		}
		if i%2 == 0 {
			put(m.AtS, w["timeline_open"])
			continue
		}
		put(m.AtS, w["timeline_seen"])
		from := a.Marks[i-1].AtS
		say("timeline_wait", map[string]string{"n": strconv.Itoa((i + 1) / 2), "time": seconds(m.AtS - from)})
		// Only calculate a lead when a new write was actually observed within this
		// pair. An old cached copy cannot tell us when Steam was ready to paint.
		if tr.Partial {
			continue
		}
		for _, asset := range []string{"icon", "hero"} {
			changed, stable := false, -1.0
			for _, e := range tr.Events {
				if e.Asset != asset || e.AtS < from || e.AtS > m.AtS {
					continue
				}
				if e.Kind == "settled" && changed {
					stable = e.AtS
					continue
				}
				changed = e.Kind == "appeared" || e.Kind == "changed"
				stable = -1
			}
			if stable >= 0 && m.AtS-stable >= 0.1 {
				say("timeline_lead", map[string]string{"asset": w["image_"+asset], "time": seconds(m.AtS - stable)})
			}
		}
	}
	if lib == nil && len(a.Marks) == 0 {
		say("timeline_empty", nil)
	} else if lib == nil && len(a.Marks)%2 != 0 {
		say("timeline_odd", nil)
	}
	if tr.Partial || a.Partial {
		say("timeline_partial", nil)
	}
	for _, e := range tr.Events {
		put(e.AtS, w["image_"+e.Asset]+" · "+w["timeline_"+e.Kind])
	}
	for _, at := range tr.TCPAtS {
		put(at, w["timeline_tcp"])
	}
	if st := a.Steam; st != nil {
		for _, at := range st.NetworkAtS {
			put(at, w["timeline_net"])
		}
		for _, at := range st.TLSAtS {
			put(at, w["timeline_tls"])
		}
		for _, at := range st.DetailsAtS {
			put(at, w["timeline_details"])
		}
	}
	prev := ""
	for _, x := range a.Samples {
		if x.Window == "timeout" {
			put(x.AtS, w["timeline_timeout"])
		}
		if x.Window == "ok" && prev != "ok" {
			put(x.AtS, w["timeline_reply"])
		}
		prev = x.Window
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(a.at, b.at) })
	for i := 0; i < len(entries); {
		e := entries[i]
		j := i + 1
		for j < len(entries) && entries[j] == e {
			j++
		}
		if j-i > 1 {
			e.label += " × " + strconv.Itoa(j-i)
		}
		v.Rows = append(v.Rows, []string{appClock(t, e.at), e.label})
		i = j
	}
	return v
}

func ReceiveRate(t *locales.Texts, n int64) string {
	if n < 0 {
		return "—"
	}
	return appBytes(t, n) + t.App["download_per_sec"]
}

func downloadTable(t *locales.Texts, d *probe.DownloadResult) *AppTable {
	if d == nil {
		return nil
	}
	w := t.App
	v := &AppTable{Title: w["download"], Note: w["download_note"], Columns: []string{t.Tools["at"], w["download_in"], w["download_cpu"], w["download_busy"], w["download_read"], w["download_write"]}}
	if d.State != "recorded" {
		v.Summary = []string{w["download_"+d.State]}
		return v
	}
	rate := func(n int64) string { return ReceiveRate(t, n) }
	v.Summary = []string{locales.Fill(w["download_sum"], map[string]string{"peak": rate(d.Peak), "n": strconv.Itoa(len(d.Pauses)), "samples": strconv.Itoa(len(d.Samples))})}
	if d.Partial {
		v.Summary = append(v.Summary, w["download_partial"])
	}
	if len(d.Samples) < 5 {
		v.Summary = append(v.Summary, w["download_short"])
	} else if d.Peak < 256<<10 {
		v.Summary = append(v.Summary, w["download_quiet"])
	}
	for _, p := range d.Pauses {
		label := locales.Fill(w["download_pause"], map[string]string{"from": appClock(t, float64(p.From)), "to": appClock(t, float64(p.To)), "before": rate(p.Before), "low": rate(p.Lowest)})
		if p.Disk >= 2 {
			label += " · " + w["download_disk_match"]
		}
		if p.CPU >= 2 {
			label += " · " + w["download_cpu_match"]
		}
		v.Summary = append(v.Summary, label)
	}
	if len(d.Samples) >= 2 {
		v.Series = make([][]int64, 3)
	}
	for _, s := range d.Samples {
		busy, read, write := "—", "—", "—"
		active := int64(-1)
		if s.Disk != nil {
			read, write = rate(s.Disk.Read), rate(s.Disk.Write)
			if s.Disk.Busy != nil {
				busy = appPercent(*s.Disk.Busy)
				active = int64(*s.Disk.Busy)
			}
		}
		v.Rows = append(v.Rows, []string{appClock(t, float64(s.End)), rate(s.Rate), appPercent(s.CPU), busy, read, write})
		if len(v.Series) > 0 {
			v.Series[0] = append(v.Series[0], s.Rate)
			v.Series[1] = append(v.Series[1], int64(s.CPU))
			v.Series[2] = append(v.Series[2], active)
			v.Pauses = append(v.Pauses, slices.ContainsFunc(d.Pauses, func(p probe.DownloadPause) bool { return s.End > p.From && s.End <= p.To }))
		}
	}
	return v
}

func writeAppTable(w func(string, ...any), v *AppTable) {
	if v == nil {
		return
	}
	w("\n### %s\n\n", v.Title)
	for _, line := range v.Summary {
		w("- %s\n", line)
	}
	w("\n%s\n\n", v.Note)
	if len(v.Rows) == 0 {
		return
	}
	w("| %s |\n|%s\n", strings.Join(v.Columns, " | "), strings.Repeat("---|", len(v.Columns)))
	for _, row := range v.Rows {
		w("|")
		for _, s := range row {
			w(" %s |", cell(s))
		}
		w("\n")
	}
}
