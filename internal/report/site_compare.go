package report

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

// SiteSummary deliberately has no URLs, addresses, headers, raw errors or free-form page text.
// A repeat needs only the previous measurements, never a second full network record.
type SiteSummary struct {
	Saved      bool                  `json:"saved,omitempty"` // selected from local history for this comparison
	Started    time.Time             `json:"started"`
	Verdict    rules.Verdict         `json:"verdict"`
	Stages     map[string]SiteTiming `json:"stages"`
	HTTP       int                   `json:"http,omitempty"`
	Browser    bool                  `json:"browser,omitempty"`
	Visible    bool                  `json:"visible,omitempty"`
	HAR        bool                  `json:"har,omitempty"`
	DOM        int64                 `json:"dom_ms,omitempty"`
	Paint      int64                 `json:"paint_ms,omitempty"`
	Images     *probe.ImageProgress  `json:"images,omitempty"`
	Load       int64                 `json:"load_ms,omitempty"`
	Requests   int                   `json:"requests,omitempty"`
	Failed     int                   `json:"failed,omitempty"`
	StallBytes int64                 `json:"stall_bytes,omitempty"`
	Retry      string                `json:"retry,omitempty"`
}

type SiteTiming struct {
	Status string `json:"status"`
	Ms     int64  `json:"ms"`
}

func SummarizeSite(res *probe.Result, verdict rules.Verdict) SiteSummary {
	out := SiteSummary{Started: res.Started, Verdict: verdict, Visible: res.Interactive, Stages: map[string]SiteTiming{}}
	for _, s := range res.Steps {
		switch s.ID {
		case "dns", "tcp", "tls", "http", "browser", "res":
			out.Stages[s.ID] = SiteTiming{s.Status, s.Ms}
		case "own":
			out.HAR = true
		}
		switch s.ID {
		case "http":
			out.HTTP, _ = strconv.Atoi(s.Facts["http.status"])
		case "browser":
			if br, ok := s.Evidence["browser"].(probe.BrowserResult); ok {
				out.Visible = out.Visible || br.Visible
				if br.Status == "ok" {
					out.Browser = true
					out.DOM, out.Load = br.DomMs, br.LoadMs
					out.Requests, out.Failed = br.Requests, br.Failed
					if !out.Visible {
						out.Paint, out.Images = br.PaintMs, br.Images
					}
				}
			}
		case "res":
			out.Retry = s.Facts["res.retry"]
			if s.Facts["res.stall"] == "true" {
				hosts, _ := s.Evidence["hosts"].([]*probe.HostCheck)
				for _, h := range hosts {
					if h.Result == "stall" && !h.BrowserOK && !slices.Contains(h.Kinds, "ads") {
						out.StallBytes = h.Bytes
						break
					}
				}
			}
		}
	}
	return out
}

type SiteComparison struct {
	Rows []SiteRow `json:"rows"`
	Note string    `json:"note"`
}

type SiteRow struct {
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// CompareSite renders the same values for the window and Markdown. A failed
// request can finish sooner than a successful one, so durations never imply a fix.
func CompareSite(before, after SiteSummary, t *locales.Texts) *SiteComparison {
	ui := t.UI
	c := &SiteComparison{Note: ui["compare_hint"]}
	if before.Visible != after.Visible || before.HAR != after.HAR {
		c.Note = ui["compare_modes"]
	} else if before.Browser && after.Browser && !before.Visible && (before.Load > 0) != (after.Load > 0) {
		c.Note = ui["compare_variable"]
	}
	if before.Saved {
		c.Note = ui["compare_saved_note"] + " " + c.Note
	}
	row := func(key string, value func(SiteSummary) string) {
		a, b := value(before), value(after)
		if a == "" && b == "" {
			return
		}
		if a == "" {
			a = "—"
		}
		if b == "" {
			b = "—"
		}
		c.Rows = append(c.Rows, SiteRow{ui["compare_"+key], a, b})
	}
	row("verdict", func(s SiteSummary) string { return t.Diagnoses[s.Verdict.ID].Title })
	if before.Verdict.Revision != after.Verdict.Revision {
		row("rules", func(s SiteSummary) string { return ruleLabel(t, s.Verdict.Revision) })
		c.Note = ui["compare_rules_note"] + " " + c.Note
	}
	layout := "15:04:05"
	if before.Started.Format("2006-01-02") != after.Started.Format("2006-01-02") {
		layout = "02.01.2006 15:04:05"
		if t.Language == "en" {
			layout = "2006-01-02 15:04:05"
		}
	}
	row("time", func(s SiteSummary) string { return s.Started.Format(layout) })
	ms := func(n int64) string {
		if n == 0 {
			return "<1 " + t.Report["ms"]
		}
		return fmt.Sprintf("%d %s", n, t.Report["ms"])
	}
	for _, id := range []string{"dns", "tcp", "tls", "http"} {
		row(id, func(s SiteSummary) string {
			step := s.Stages[id]
			if id == "http" {
				if s.HTTP > 0 {
					return strconv.Itoa(s.HTTP)
				}
				if step.Status == "ok" || step.Status == "warn" {
					return ""
				}
			}
			switch step.Status {
			case "ok":
				return ms(step.Ms)
			case "warn":
				return ui["compare_warn"] + " · " + ms(step.Ms)
			case "fail":
				return ui["compare_failed"]
			case "error":
				return t.Results["error"]
			default:
				return ""
			}
		})
	}
	row("paint", func(s SiteSummary) string {
		if s.Paint <= 0 {
			return ""
		}
		return ms(s.Paint)
	})
	row("load", func(s SiteSummary) string {
		if !s.Browser || s.Visible {
			if s.Stages["browser"].Status == "fail" {
				return ui["compare_failed"]
			}
			return ""
		}
		if s.Load == 0 {
			return ui["compare_unfinished"]
		}
		return ms(s.Load)
	})
	row("images", func(s SiteSummary) string {
		if s.Images == nil || s.Images.Total <= 0 {
			return ""
		}
		return fmt.Sprintf("%d / %d", s.Images.Received, s.Images.Total)
	})
	row("last_image", func(s SiteSummary) string {
		if s.Images == nil || s.Images.Total <= 0 {
			return ""
		}
		// A page that lost half its images must not appear faster.
		if s.Images.Received != s.Images.Total {
			return ui["compare_images_incomplete"]
		}
		if s.Images.LastMs <= 0 {
			return ""
		}
		return ms(s.Images.LastMs)
	})
	row("requests", func(s SiteSummary) string {
		if !s.Browser || s.Requests == 0 {
			return ""
		}
		return fmt.Sprintf("%d / %d", s.Failed, s.Requests)
	})
	row("retry", func(s SiteSummary) string {
		if s.Retry == "" {
			return ""
		}
		return ui["compare_retry_"+s.Retry]
	})
	if before.StallBytes > 0 || after.StallBytes > 0 {
		row("stall", func(s SiteSummary) string {
			if s.StallBytes > 0 {
				return locales.Fill(ui["compare_bytes"], map[string]string{"n": strconv.FormatInt(s.StallBytes, 10)})
			}
			if s.Browser && s.Load > 0 && s.Stages["res"].Status == "ok" {
				return ui["compare_not_seen"]
			}
			return ""
		})
	}
	return c
}
