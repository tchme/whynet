package report

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"whynet/locales"
)

var archiveFooters = sync.OnceValue(func() map[string]bool {
	valid := map[string]bool{}
	for _, lang := range []string{"ru", "en"} {
		if t, err := locales.Load(lang); err == nil {
			valid[strings.ToLower(t.Report["footer"])] = true
		}
	}
	return valid
})
var placeholder = regexp.MustCompile(`\{([a-zA-Z0-9._-]+)\}`)

type ArchiveView struct {
	Cards   [2]*ArchiveCard `json:"cards"`
	Table   *AppTable       `json:"table,omitempty"`
	Added   []string        `json:"added,omitempty"`
	Missing []string        `json:"missing,omitempty"`
	Note    string          `json:"note,omitempty"`
}

type ArchiveCard struct {
	Title     string   `json:"title"`
	At        string   `json:"at"`
	Version   string   `json:"version"`
	Target    string   `json:"target"`
	Verdict   string   `json:"verdict"`
	Issues    []string `json:"issues"`
	Preview   string   `json:"preview"`
	Truncated bool     `json:"truncated"`
	Repeat    *Repeat  `json:"repeat,omitempty"`
	metrics   []archiveMetric
	issues    map[string]string
}

type archiveMetric struct{ key, name, value string }

func (v *ArchiveCard) issue(key, label string) {
	if _, ok := v.issues[key]; !ok && label != "" {
		v.issues[key] = label
		v.Issues = append(v.Issues, label)
	}
}
func (v *ArchiveCard) metric(key, name string, value any) {
	if name != "" {
		v.metrics = append(v.metrics, archiveMetric{key, name, fmt.Sprint(value)})
	}
}

func ArchiveTable(pair [2]*Archive, t *locales.Texts) *ArchiveView {
	w := t.Tools
	view := &ArchiveView{}
	table := &AppTable{Title: w["archive_metrics"], Columns: []string{w["archive_metric"]}}
	index := map[string]int{}
	for i, a := range pair {
		if a == nil {
			continue
		}
		c := a.card(t)
		view.Cards[i] = c
		col := len(table.Columns)
		table.Columns = append(table.Columns, w[[]string{"archive_left", "archive_right"}[i]])
		for j := range table.Rows {
			table.Rows[j] = append(table.Rows[j], "—")
		}
		for _, m := range c.metrics {
			row, exists := index[m.key]
			if !exists {
				row = len(table.Rows)
				index[m.key] = row
				cells := []string{m.name, "—", "—"}
				table.Rows = append(table.Rows, cells[:col+1])
			}
			table.Rows[row][col] = m.value
		}
	}
	if len(table.Rows) > 0 {
		view.Table = table
	}
	left, right := view.Cards[0], view.Cards[1]
	if left != nil && right != nil {
		if pair[0].kind != pair[1].kind || !sameSubject(pair[0], pair[1], left, right) {
			view.Note = w["archive_different"]
			view.Table = nil
			return view
		}
		for _, key := range slices.Sorted(maps.Keys(right.issues)) {
			if _, ok := left.issues[key]; !ok {
				view.Added = append(view.Added, right.issues[key])
			}
		}
		for _, key := range slices.Sorted(maps.Keys(left.issues)) {
			if _, ok := right.issues[key]; !ok {
				view.Missing = append(view.Missing, left.issues[key])
			}
		}
		view.Note = w["archive_compare_note"]
		if len(view.Added)+len(view.Missing) == 0 {
			view.Note = w["archive_same"] + " " + view.Note
		}
		if pair[0].saved.Check.Started.After(pair[1].saved.Check.Started) {
			view.Note = w["archive_reversed"] + " " + view.Note
		}
	}
	return view
}

func sameSubject(a, b *Archive, l, r *ArchiveCard) bool {
	switch a.kind {
	case "site":
		return a.repeat != nil && b.repeat != nil && samePage(a.repeat.Target, b.repeat.Target)
	case "series", "app":
		return l.Target != "" && strings.EqualFold(l.Target, r.Target)
	case "live", "monitor":
		return a.repeat != nil && b.repeat != nil && l.Target == r.Target
	}
	return true
}

func (a *Archive) card(t *locales.Texts) *ArchiveCard {
	d := &a.saved
	c, w := &d.Check, t.Tools
	v := &ArchiveCard{At: c.Started.Format("02.01.2006 15:04:05 -07:00"), Version: a.version, Preview: a.preview, Truncated: a.truncated, Repeat: a.repeat, issues: map[string]string{}}
	if a.repeat != nil {
		v.Target = a.repeat.Target
	}
	facts := map[string]string{}
	for _, s := range c.Steps {
		for k, value := range s.Facts {
			if len(k) < 80 && len(value) < 128 {
				facts[k] = value
			}
		}
	}
	// Substitute only placeholders authored in the bundled translation, once.
	title := func(label, alt string) string {
		return placeholder.ReplaceAllStringFunc(cmp.Or(label, alt), func(p string) string {
			return cmp.Or(facts[p[1:len(p)-1]], "—")
		})
	}
	ms := func(n float64) string { return t.Decimal(strconv.FormatFloat(n, 'f', 1, 64)) + " " + t.Report["ms"] }
	diagnosis := t.ToolDiagnoses
	v.Title = w[a.kind]
	switch a.kind {
	case "site":
		v.Title = t.UI["site_title"]
		diagnosis = t.Diagnoses
		if v.Target == "" {
			v.Target = c.Host
		}
	case "health":
		v.Title = t.UI["health_title"]
		v.Verdict = locales.Fill(w["archive_findings"], map[string]string{"n": strconv.Itoa(len(d.health))})
		for _, f := range d.health {
			if f.Kind != "info" {
				v.issue("finding."+f.ID, title(t.HealthFindings[f.ID].Title, w["archive_finding_legacy"]+" · "+f.ID))
			}
		}
	case "sites":
		v.Title = w["archive_sites"]
		diagnosis = t.SitesDiagnoses
		for _, host := range slices.Sorted(maps.Keys(d.Sites)) {
			id := d.Sites[host].ID
			label := cmp.Or(t.SiteRow(id), w["archive_finding_legacy"]+" · "+id)
			v.metric("site."+host, host, label)
			switch id {
			case "all_ok", "browser_ok", "http_reached", "bot_check", "https_intercepted", "unknown":
			default:
				v.issue("site."+host+"."+id, host+" · "+label)
			}
		}
	case "app":
		diagnosis = t.AppDiagnoses
		v.Title = t.UI["app_title"]
		v.metric("servers", w["archive_servers"], c.Servers)
		if c.Activity != nil {
			v.metric("marks", w["archive_marks"], c.Activity.Marks)
			if lib := c.Activity.Library; lib != nil {
				v.metric("games", w["archive_games"], lib.Games)
				v.metric("changes", w["archive_images"], lib.Changes)
			}
			if x := c.Activity.Download; x != nil {
				v.metric("pauses", w["archive_pauses"], x.Pauses)
				if x.Pauses > 0 {
					v.issue("pauses", w["archive_pauses"])
				}
			}
		}
	case "live":
		diagnosis = t.LiveDiagnoses
		v.Title = t.Live["load_passive"]
		v.metric("spikes", w["archive_spikes"], c.Spikes)
		if c.Spikes > 0 {
			v.issue("spikes", w["archive_spikes"])
		}
		for _, link := range c.Links {
			label := t.Live["link_"+link.ID]
			if label == "" || link.Sent < 1 {
				continue
			}
			v.metric("loss."+link.ID, label+" · "+w["archive_lost"], fmt.Sprintf("%d / %d", link.Lost, link.Sent))
			if link.Lost < link.Sent {
				v.metric("median."+link.ID, label+" · "+w["archive_median"], ms(link.Median))
				v.metric("worst."+link.ID, label+" · "+w["archive_worst"], ms(link.Worst))
			}
			if link.State == "unstable" {
				v.issue("link."+link.ID, label+" · "+w["archive_unstable"])
			}
		}
	case "load":
		diagnosis = t.LoadDiagnoses
		v.Title = t.Live["load_title"]
		v.metric("budget", t.Live["load_budget"], fmt.Sprint(c.Budget, " ", t.Live["load_unit"]))
		for _, ph := range c.Phases {
			label := t.Live["load_"+ph.Name]
			if label == "" {
				continue
			}
			if ph.State == "failed" {
				v.issue("failed."+ph.Name, label+" · "+t.Live["load_failed"])
			}
			for _, id := range []string{"router", "ctl_ru", "ctl_world"} {
				p := ph.Pings[id]
				if p != nil && int(p.Samples) > p.Lost {
					v.metric(ph.Name+"."+id, label+" · "+t.Live["link_"+id], ms(p.Median))
				}
			}
		}
	case "monitor":
		m := c.Monitor
		v.metric("duration", w["duration"], fmt.Sprint(m.Seconds, " ", w["seconds"]))
		v.metric("samples", w["archive_samples"], m.Samples)
		if m.Slow != nil {
			v.metric("slow", w["archive_watch_spikes"], *m.Slow)
			if *m.Slow > 0 {
				v.issue("slow", w["archive_watch_spikes"])
			}
		}
		v.metric("incidents", w["archive_outages"], m.Incidents)
		if m.Incidents > 0 {
			v.issue("outages", w["archive_outages"])
		}
		if s := c.Service; s != nil {
			v.metric("success", w["archive_success"], s.Success)
			v.metric("errors", w["archive_errors"], s.Errors)
			if s.Errors > 0 {
				v.issue("service", w["archive_errors"])
			}
		}
	case "series":
		s := c.Series
		v.metric("attempts", w["archive_samples"], s.Attempts)
		v.metric("success", w["archive_success"], s.Success)
		v.metric("timeout", w["archive_timeouts"], s.Timeouts)
		if s.Timeouts > 0 {
			v.issue("timeouts", w["archive_timeouts"])
		}
		if s.Success > 0 {
			v.metric("median", w["archive_median"], ms(float64(s.Median)))
		}
		if s.Attempts > 0 {
			v.metric("worst", w["archive_worst"], ms(float64(s.Worst)))
		}
	case "journal":
		v.metric("period", w["archive_hours"], c.Journal.Hours)
		v.metric("events", w["archive_events"], c.Journal.Entries)
	}
	if a.kind != "health" {
		id := d.Verdict.ID
		v.Verdict = title(diagnosis[id].Title, w["archive_legacy"])
		switch id {
		case "all_ok", "http_reached", "browser_ok", "unknown", "app_ok", "app_download_steady", "sites_ok", "series_ok", "load_close", "live_stable", "watch_quiet", "log_quiet":
		default:
			if diagnosis[id].Title != "" {
				v.issue("verdict."+id, v.Verdict)
			}
		}
	}
	if c.Seconds > 0 {
		v.metric("duration", w["duration"], t.Decimal(fmt.Sprintf("%.1f", c.Seconds))+" "+w["seconds"])
	}
	if c.Combined != nil {
		v.metric("combined", w["archive_timeline"], c.Combined.Events)
	}
	for _, step := range c.Steps {
		name := cmp.Or(t.Steps[step.ID].Name, w["archive_legacy_step"]+" · "+step.ID)
		mark := step.Status
		if a.kind == "health" && mark == "ok" {
			// The saved step describes collection. Show the verdict made
			// at the time, without applying today's rules to an old report.
			for _, f := range d.health {
				if !appliesToArea(f.Area, step.ID) {
					continue
				}
				if f.Kind == "problem" {
					mark = "fail"
					break
				}
				if f.Kind == "advice" {
					mark = "warn"
				}
			}
		}
		status := cmp.Or(w["archive_"+mark], mark)
		if step.Status != "skip" && step.Ms > 0 {
			status += " · " + strconv.FormatInt(step.Ms, 10) + " " + t.Report["ms"]
		}
		v.metric("step."+step.ID, name, status)
		if a.kind == "health" {
			v.windowsMetrics(t, step)
		}
		if step.Status == "fail" || step.Status == "warn" {
			v.issue("step."+step.ID+"."+step.Status, name+" · "+w["archive_"+step.Status])
		}
		if code := step.Facts["http.status"]; step.ID == "http" && len(code) == 3 {
			if n, err := strconv.Atoi(code); err == nil && n >= 100 && n <= 599 {
				v.metric("http.code", w["archive_http"], n)
			}
		}
	}
	return v
}
