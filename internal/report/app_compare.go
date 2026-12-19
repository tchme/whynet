package report

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
)

// AppSummary intentionally contains no server list, paths, game ID, window
// title or previous summary. Only the chosen reference run survives a repeat.
type AppSummary struct {
	Artwork     *probe.SteamArtwork `json:"artwork,omitempty"`
	Started     time.Time           `json:"started"`
	Seconds     int                 `json:"seconds"`
	Connections int                 `json:"tcp_connections"`
	WaitMs      int64               `json:"observed_wait_ms"`
	Stuck       int                 `json:"unanswered"`
	Cut         int                 `json:"cut"`
	CPU         int                 `json:"peak_cpu_pct"`
	Thread      int                 `json:"peak_thread_pct"`
	WindowMs    int64               `json:"max_window_reply_ms"`
	Checks      int                 `json:"window_checks"`
	Timeouts    int                 `json:"window_timeouts"`
	Steam       bool                `json:"steam"`
	WebErrors   int                 `json:"web_errors"`
	UDP         bool                `json:"udp"`
	Gaps        int                 `json:"udp_gaps"`
	Partial     bool                `json:"partial,omitempty"`
}

func SummarizeApp(r *probe.AppResult) AppSummary {
	s := AppSummary{Started: r.Started, Seconds: int(r.Seconds + 0.5), CPU: -1, Thread: -1, WebErrors: -1, WindowMs: -1, WaitMs: -1, Gaps: -1}
	for _, v := range r.Servers {
		s.Connections += v.Conns
		s.Stuck += v.Stuck
		s.Cut += v.Cut
		if v.WaitMs > 0 {
			s.WaitMs = max(s.WaitMs, v.WaitMs)
		}
	}
	s.UDP = r.UDP.State != "" && r.UDP.State != "off"
	if r.UDP.State == "recorded" {
		for _, u := range r.UDP.Servers {
			if u.Steady {
				s.Gaps = max(0, s.Gaps) + u.Gaps
			}
		}
	}
	a := r.Activity
	if a == nil {
		s.Partial = true
		return s
	}
	s.Partial = a.Partial
	s.Artwork = a.Artwork
	s.Steam = a.Profile == "steam"
	if st := a.Steam; st != nil && st.Logs == 2 && !st.LogGap {
		s.WebErrors = len(st.NetworkAtS) + len(st.TLSAtS)
	}
	for _, x := range a.Samples {
		s.CPU = max(s.CPU, x.CPU)
		s.Thread = max(s.Thread, x.Thread)
		if x.Window != "" {
			s.Checks++
		}
		if x.Window == "timeout" {
			s.Timeouts++
		}
		if x.Window == "ok" && x.WindowMs > 0 {
			s.WindowMs = max(s.WindowMs, x.WindowMs)
		}
	}
	return s
}

func CompareApp(before, after AppSummary, t *locales.Texts) *SiteComparison {
	w := t.App
	c := &SiteComparison{Note: w["compare_note"]}
	if before.Partial || after.Partial {
		c.Note += " " + w["partial"]
	}
	row := func(key string, f func(AppSummary) string) {
		c.Rows = append(c.Rows, SiteRow{Label: w[key], Before: f(before), After: f(after)})
	}
	value := func(n int, unit string) string {
		if n < 0 {
			return "—"
		}
		return strconv.Itoa(n) + unit
	}
	ms := " " + t.Report["ms"]
	// Compute changes from measurements, never from localized display text.
	// A difference is descriptive. It does not assign a cause to the delay.
	metric := func(key string, left, right int, unit, deltaUnit string) {
		after := value(right, unit)
		if left >= 0 && right >= 0 && left != right {
			after += fmt.Sprintf(" (%+d%s)", right-left, deltaUnit)
		}
		c.Rows = append(c.Rows, SiteRow{Label: w[key], Before: value(left, unit), After: after})
	}
	row("cmp_time", func(s AppSummary) string { return s.Started.Format("15:04:05") })
	row("cmp_duration", func(s AppSummary) string { return value(s.Seconds, " "+w["cmp_seconds"]) })
	metric("cmp_tcp", before.Connections, after.Connections, "", "")
	metric("cmp_wait", int(before.WaitMs), int(after.WaitMs), ms, ms)
	row("cmp_bad", func(s AppSummary) string {
		if s.Connections == 0 {
			return "—"
		}
		return strconv.Itoa(s.Stuck) + " / " + strconv.Itoa(s.Cut)
	})
	if before.Steam || after.Steam {
		metric("cmp_web", before.WebErrors, after.WebErrors, "", "")
	}
	metric("cmp_cpu", before.CPU, after.CPU, "%", " "+w["cmp_points"])
	metric("cmp_thread", before.Thread, after.Thread, "%", " "+w["cmp_points"])
	metric("cmp_reply", int(before.WindowMs), int(after.WindowMs), ms, ms)
	row("cmp_missed", func(s AppSummary) string {
		if s.Checks == 0 {
			return "—"
		}
		return strconv.Itoa(s.Timeouts) + " / " + strconv.Itoa(s.Checks)
	})
	if before.UDP || after.UDP {
		metric("cmp_udp", before.Gaps, after.Gaps, "", "")
	}
	if before.Artwork != nil && after.Artwork != nil {
		left, right := artworkRows(t, before.Artwork), artworkRows(t, after.Artwork)
		describe := func(im SteamImageRow) string {
			return strings.TrimSpace(im.Local + " " + im.Timing + " " + im.Online)
		}
		for i, im := range left {
			c.Rows = append(c.Rows, SiteRow{Label: im.Label, Before: describe(im), After: describe(right[i])})
		}
	}
	return c
}
