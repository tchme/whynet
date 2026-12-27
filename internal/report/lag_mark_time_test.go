package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

func TestLagMarkRelativeTime(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 50, 0, time.UTC)
	link := live.Link{ID: live.Router, Kind: "wifi"}
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			names := map[string]string{link.ID: LinkName(tx, link)}
			for _, c := range []struct {
				ago         float64
				ru, en, raw string
			}{
				{2.5, "за 2,5 с до отметки", "2.5 s before the mark", "2.5 s before mark"},
				{0, "в момент отметки", "at the mark", "at mark"},
				{-0.5, "через 0,5 с после отметки", "0.5 s after the mark", "0.5 s after mark"},
			} {
				when := c.en
				if lang == "ru" {
					when = c.ru
				}
				for _, lost := range []bool{false, true} {
					mark := live.LagMark{At: at, Spike: true, Link: link.ID, AgoS: c.ago, Lost: lost, HasReply: !lost, CPU: -1}
					event := "missed reply"
					if !lost {
						mark.WorstMs, event = 180, "spike"
					}
					res := &live.Result{Started: at.Add(-50 * time.Second), Seconds: 180, Links: []live.LinkStats{{Link: link, Sent: 360}}, Lags: []live.LagMark{mark}}
					md := LiveMarkdown(res, rules.Verdict{ID: "live_stable"}, tx, true, nil)
					for _, short := range []bool{true, false} {
						text := LagText(tx, mark, names, short)
						if !strings.Contains(text, when) || !strings.Contains(text, names[link.ID]) || !short && !strings.Contains(md, text) {
							t.Errorf("%s, short %t: want %q in %q and full text in report", event, short, when, text)
						}
					}
					if !strings.Contains(md, "network event: "+event+" "+c.raw+"; link: router;") {
						t.Errorf("wrong report time for %s %s", event, c.raw)
					}
				}
			}
			calm := live.LagMark{At: at, CPU: -1}
			res := &live.Result{Started: at.Add(-50 * time.Second), Seconds: 180, Lags: []live.LagMark{calm}}
			if !strings.Contains(LiveMarkdown(res, rules.Verdict{ID: "live_stable"}, tx, true, nil), "network event: none; link: -; worst: —") || LagText(tx, calm, names, true) != tx.Live["lag_short_calm"] {
				t.Error("a mark without a nearby event acquired a time or a peak")
			}
		})
	}
}
