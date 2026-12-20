package report

import (
	"fmt"
	"strconv"
	"strings"
	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
)

func eventText(t *locales.Texts, e probe.TimedEvent) string {
	w := t.Tools
	fill := func(k string) string {
		return locales.Fill(w[k], map[string]string{
			"v": strconv.Itoa(e.Value), "b": strconv.Itoa(e.Other), "link": t.Live["link_"+e.Detail],
			"kind": w["stage_"+e.Detail],
		})
	}
	switch e.Source {
	case "windows":
		return w["event_"+e.Kind] + " · " + w["source_"+e.Detail] + " · " + strconv.Itoa(e.Value)
	case "app":
		switch e.Kind {
		case "artwork":
			asset, change, _ := strings.Cut(e.Detail, ".")
			return t.App["image_"+asset] + " · " + t.App["timeline_"+change]
		case "timeout", "reply", "net", "tls", "details", "tcp":
			return t.App["timeline_"+e.Kind]
		}
	case "network":
		if e.Kind == "spike" && e.Value == 0 {
			return fill("ev_loss")
		}
	case "service":
		detail := w["stage_"+e.Detail]
		if e.Value > 0 {
			detail += " " + strconv.Itoa(e.Value)
		}
		return detail + " · " + strconv.Itoa(e.Other) + " " + t.Report["ms"]
	}
	return fill("ev_" + e.Kind)
}
func combinedTable(t *locales.Texts, l *probe.Timeline) *AppTable {
	if l == nil {
		return nil
	}
	w := t.Tools
	v := &AppTable{Title: w["combined"], Note: w["combined_note"], Columns: []string{w["at"], w["source"], w["event"]}}
	for _, e := range l.Events {
		v.Rows = append(v.Rows, []string{e.At.Format("15:04:05.000"), w["from_"+e.Source], eventText(t, e)})
	}
	if l.Controls > 0 {
		v.Summary = append(v.Summary, locales.Fill(w["combined_ticks"], map[string]string{"n": strconv.Itoa(l.Controls)}))
	}
	if l.Partial {
		v.Summary = append(v.Summary, w["combined_partial"])
	}
	if len(l.Events) == 0 {
		v.Summary = append(v.Summary, w["combined_empty"])
	}
	return v
}

func serviceTable(t *locales.Texts, s *inspect.ServiceWatch) *AppTable {
	if s == nil {
		return nil
	}
	w := t.Tools
	v := &AppTable{Title: w["service_title"] + " · " + s.Host, Note: w["service_note"],
		Columns: []string{w["at"], w["outcome"], w["service_pair"], w["dns"], "TCP", "TLS", "HTTP", w["total"]}}
	v.Summary = []string{locales.Fill(w["service_counts"], map[string]string{"ok": strconv.Itoa(s.Success), "n": strconv.Itoa(len(s.Samples)), "miss": strconv.Itoa(s.WithReplies)})}
	if s.Stopped != "" {
		v.Summary = append(v.Summary, w["stop_"+s.Stopped])
	}
	ms := func(n int64) string {
		if n <= 0 {
			return "—"
		}
		return strconv.FormatInt(n, 10) + " " + t.Report["ms"]
	}
	for _, x := range s.Samples {
		state := w["stage_"+x.Stage]
		if x.Status != 0 {
			state += " " + strconv.Itoa(x.Status)
		}
		if x.Timeout {
			state += " · " + w["timed_out"]
		}
		pair := w["pair_unconfirmed"]
		if x.Controls {
			pair = w["pair_ok"]
		}
		v.Rows = append(v.Rows, []string{x.At.Format("15:04:05"), state, pair, ms(x.DNSMs), ms(x.TCPMs), ms(x.TLSMs), ms(x.HTTPMs), ms(x.TotalMs)})
	}
	return v
}

func megabits(t *locales.Texts, bytesPerSecond int64) string {
	if bytesPerSecond > 0 && bytesPerSecond < 1250 {
		return "<" + t.Decimal("0.01")
	}
	return t.Decimal(fmt.Sprintf("%.2f", float64(bytesPerSecond)/125000))
}

// Names are available to the interactive view only. Both report variants
// and the support letter use no names of unrelated applications.
func trafficTables(t *locales.Texts, d *live.TrafficSummary, names bool) []*AppTable {
	if d == nil {
		return nil
	}
	w := t.Tools
	header := []string{w["traffic_app"], w["receive"], w["send"]}
	v := &AppTable{Title: w["traffic_title"], Columns: header, Note: w["traffic_note"]}
	if d.State != "recorded" {
		v.Summary = []string{w["meter_"+d.State]}
		return []*AppTable{v}
	}
	v.Summary = []string{locales.Fill(w["average"], map[string]string{"n": strconv.Itoa(d.Seconds)})}
	if d.Limited {
		v.Summary = append(v.Summary, w["meter_limit"])
	}
	row := func(x live.Transfer) []string {
		label := "#" + strconv.Itoa(x.Rank)
		if names {
			name := x.Name
			if name == "" {
				name = w["unnamed"]
			}
			label += " · " + name
		}
		return []string{label, megabits(t, x.Down), megabits(t, x.Up)}
	}
	for _, a := range d.Average {
		v.Rows = append(v.Rows, row(a))
	}
	events := &AppTable{Title: w["traffic_events"], Note: w["traffic_scope"], Columns: append([]string{w["at"], w["event"]}, header...)}
	for _, p := range d.Windows {
		for _, x := range p.Apps {
			events.Rows = append(events.Rows, append([]string{p.At.Format("15:04:05"), w["point_"+p.Kind]}, row(x)...))
		}
	}
	if len(events.Rows) == 0 {
		return []*AppTable{v}
	}
	return []*AppTable{events, v}
}

func EvidenceTables(t *locales.Texts, l *probe.Timeline, traffic *live.TrafficSummary, s *inspect.ServiceWatch, names bool) []*AppTable {
	var tables []*AppTable
	for _, v := range []*AppTable{serviceTable(t, s), combinedTable(t, l)} {
		if v != nil {
			tables = append(tables, v)
		}
	}
	return append(tables, trafficTables(t, traffic, names)...)
}
func writeEvidence(b *strings.Builder, t *locales.Texts, l *probe.Timeline, traffic *live.TrafficSummary, s *inspect.ServiceWatch) {
	for _, v := range EvidenceTables(t, l, traffic, s, false) {
		writeAppTable(func(f string, args ...any) { fmt.Fprintf(b, f, args...) }, v)
	}
}
