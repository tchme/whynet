package report

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/locales"
)

// A support request is built from a whitelist of counters and time ranges.
// Never copy raw reports, arbitrary targets, process names or logs here.
type Letter struct {
	Title    string        `json:"title"`
	Text     string        `json:"text"`
	Note     string        `json:"note"`
	Charts   []LetterChart `json:"charts"`
	Filename string        `json:"filename"`
	Language string        `json:"language"`
}
type LetterChart struct {
	Label   string        `json:"label"`
	From    string        `json:"from"`
	To      string        `json:"to"`
	Peak    int           `json:"peak"`
	Samples []LetterPoint `json:"samples"`
}
type LetterPoint struct {
	Caption string `json:"caption"`
	Value   int    `json:"value"` // -1 when unobserved
	Height  int    `json:"height"`
}
type sample struct {
	at    time.Time
	value int
}

func (l *Letter) graph(label string, points []sample) {
	if len(points) == 0 {
		return
	}
	peak := -1
	for _, p := range points {
		peak = max(peak, p.value)
	}
	if peak < 0 {
		return
	}
	g := LetterChart{Label: label, From: points[0].at.Format("15:04:05"), To: points[len(points)-1].at.Format("15:04:05"), Peak: peak}
	for _, p := range points {
		x := LetterPoint{Value: p.value, Caption: p.at.Format("15:04:05") + " · "}
		if p.value >= 0 {
			x.Caption += strconv.Itoa(p.value)
			x.Height = 2 + int(math.Round(98*float64(p.value)/float64(max(1, peak))))
		} else {
			x.Caption += "—"
		}
		g.Samples = append(g.Samples, x)
	}
	l.Charts = append(l.Charts, g)
}

func newLetter(t *locales.Texts, at time.Time, seconds int) *Letter {
	w := t.Tools
	return &Letter{Language: t.Language, Title: w["letter_title"], Filename: "whynet-support-" + at.Format("2006-01-02-150405") + ".html", Note: w["letter_note"],
		Text: locales.Fill(w["letter_start"], map[string]string{"from": at.Format("2006-01-02 15:04:05 -07:00"), "to": at.Add(time.Duration(seconds) * time.Second).Format("2006-01-02 15:04:05 -07:00")})}
}
func (l *Letter) line(s string) { l.Text += "\n" + s }

func MonitorLetter(t *locales.Texts, r *inspect.Result) *Letter {
	if r == nil || r.Monitor == nil || r.Monitor.Samples == 0 {
		return nil
	}
	m := r.Monitor
	w := t.Tools
	l := newLetter(t, m.Started, m.Seconds)
	when := func(sec int) string { return m.Started.Add(time.Duration(sec) * time.Second).Format("15:04:05") }
	var episodes, dns, answered int
	var periods []string
	for _, e := range m.Incidents {
		if e.Kind == "dns" {
			dns++
			continue
		}
		if e.Kind != "external" {
			continue
		}
		episodes++
		if e.Router.Replies > 0 && e.Router.Replies == e.Checks {
			answered++
		}
		if len(periods) < 8 {
			if e.RecoveryGap() {
				misses := when(e.Start)
				if e.Last > e.Start {
					misses += " – " + when(e.Last)
				}
				periods = append(periods, misses+" ("+w["ev_external_restored"]+" · "+when(*e.Restored)+")")
				continue
			}
			last := w["letter_open"]
			if e.Restored != nil {
				last = when(*e.Restored)
			}
			periods = append(periods, when(e.Start)+" – "+last)
		}
	}
	l.line(locales.Fill(w["letter_incidents"], map[string]string{"n": strconv.Itoa(episodes), "router": strconv.Itoa(answered), "dns": strconv.Itoa(dns)}))
	if len(periods) > 0 {
		label := w["letter_times"]
		if len(periods) < episodes {
			label = locales.Fill(w["letter_times_first"], map[string]string{"n": strconv.Itoa(len(periods)), "total": strconv.Itoa(episodes)})
		}
		l.line(label + " " + strings.Join(periods, ", ") + ".")
	}
	for i, k := range []string{"gateway", "ru", "world"} {
		x := []live.Reach{m.Router, m.RU, m.World}[i]
		if x.Replies+x.Misses == 0 {
			continue
		}
		l.line(locales.Fill(w["letter_counts"], map[string]string{"name": w[k], "sent": strconv.Itoa(x.Misses + x.Replies), "lost": strconv.Itoa(x.Misses)}))
		var points []sample
		for j, b := range m.MinutesSeen {
			row := []live.Reach{b.Router, b.RU, b.World}[i]
			n := row.Misses
			if row.Replies+row.Misses == 0 {
				n = -1
			}
			points = append(points, sample{m.Started.Add(time.Duration(j) * time.Minute), n})
		}
		l.graph(w[k]+" · "+w["letter_minute"], points)
	}
	if m.SlowCount > 0 {
		l.line(locales.Fill(w["slow_count"], map[string]string{"n": strconv.Itoa(m.SlowCount)}))
	}
	if a := r.Service; a != nil && len(a.Samples) > 0 {
		l.line(locales.Fill(w["letter_service"], map[string]string{"n": strconv.Itoa(len(a.Samples)), "ok": strconv.Itoa(a.Success)}))
	}
	if r.Facts["watch.partial"] == "true" || r.Facts["watch.service_partial"] == "true" || r.Facts["watch.local"] == "true" || m.VPN || m.Truncated || m.Gaps > 0 {
		l.line(w["letter_limited"])
	}
	l.line(w["letter_end"])
	return l
}
func GameLetter(t *locales.Texts, r *live.Result) *Letter {
	if r == nil || r.Seconds <= 0 || len(r.Links) == 0 {
		return nil
	}
	w := t.Tools
	l := newLetter(t, r.Started, r.Seconds)
	measured := false
	for _, x := range r.Links {
		if x.Sent < 1 || x.ID != live.Router && x.ID != live.CtlRU && x.ID != live.CtlWorld {
			continue
		}
		measured = true
		key := map[string]string{live.Router: "gateway", live.CtlRU: "ru", live.CtlWorld: "world"}[x.ID]
		line := locales.Fill(w["letter_counts"], map[string]string{"name": w[key], "sent": strconv.Itoa(x.Sent), "lost": strconv.Itoa(x.Lost)})
		if x.Sent > x.Lost {
			line += " " + locales.Fill(w["letter_delay"], map[string]string{"usual": t.Decimal(fmt.Sprintf("%.1f", x.Median)), "max": t.Decimal(fmt.Sprintf("%.1f", x.Worst))})
		}
		l.line(line)
		var points []sample
		for _, b := range r.Buckets {
			n := -1
			if s, ok := b.Links[x.ID]; ok && !s.NoReplies {
				n = int(math.Ceil(s.Max))
			}
			points = append(points, sample{b.At, n})
		}
		l.graph(w[key]+" · "+w["letter_max"], points)
	}
	if !measured {
		return nil
	}
	if r.Facts["live.fake_answers"] == "true" || r.Facts["live.path_vpn"] == "true" || r.Facts["local.vpn"] == "true" || len(r.Errors) > 0 || r.Seconds < 30 {
		l.line(w["letter_limited"])
	}
	l.line(w["letter_end"])
	return l
}

var letterHTML = template.Must(template.New("support").Parse(`<!doctype html>
<html lang="{{.Language}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>{{.Title}}</title>
<style>
body{max-width:820px;margin:40px auto;padding:0 20px;font:16px/1.55 system-ui;color:#17233a}
h1{font-size:26px}h2{font-size:16px;margin:0 0 8px}article{white-space:pre-line}
figure{margin:24px 0;break-inside:avoid}div{display:flex;height:96px;align-items:end;border-bottom:1px solid #667890;gap:1px}
i{flex:1;background:#245ada;print-color-adjust:exact}i.missing{background:repeating-linear-gradient(45deg,#c5ceda 0 1px,white 1px 5px);height:100%}
figcaption{display:flex;justify-content:space-between;font-size:13px;color:#465775}footer{font-size:14px}
</style><main><h1>{{.Title}}</h1><article>{{.Text}}</article>
{{range .Charts}}<figure><h2>{{.Label}} · 0 – {{.Peak}}</h2><div>{{range .Samples}}<i title="{{.Caption}}" {{if lt .Value 0}}class="missing"{{else}}style="height:{{.Height}}%"{{end}}></i>{{end}}</div><figcaption><span>{{.From}}</span><span>{{.To}}</span></figcaption></figure>{{end}}
<footer>{{.Note}}</footer></main></html>`))

func (l *Letter) HTML() (string, error) {
	var b strings.Builder
	err := letterHTML.Execute(&b, l)
	return b.String(), err
}
