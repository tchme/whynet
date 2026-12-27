package main

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func TestLiveLossEpisodePresentation(t *testing.T) {
	rs, err := rules.LoadLive()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	at := start.Add(50 * time.Second)
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			a := &App{t: tx}
			res := &live.Result{Started: start, Seconds: 180,
				Facts: map[string]string{"live.seconds": "180", "live.router": "stable", "live.internet": "stable"},
				Links: []live.LinkStats{{Link: live.Link{ID: live.Router, Kind: "wifi"}, State: "stable", Sent: 360, Median: 1, P95: 1, Worst: 1}},
				Lags:  []live.LagMark{{At: at, CPU: -1}},
			}
			v := rules.Match(rs, res.Facts)
			calm := a.liveView(res, v, nil)
			if v.ID != "live_stable" || calm.Verdict.Title != tx.LiveDiagnoses[v.ID].Title || calm.Lags[0].Spike {
				t.Fatalf("quiet recording: %+v", calm.Verdict)
			}
			if md := report.LiveMarkdown(res, v, tx, true, nil); strings.Contains(md, "worst: 0.0 ms") {
				t.Error("a quiet bookmark has no peak measurement")
			}
			res.Links[0].Lost, res.Links[0].Own = 4, 4
			res.Total = 1
			res.Spikes = []live.Episode{{At: at, Link: live.Router, Seconds: 2, Lost: 4}}
			for _, mark := range []bool{false, true} {
				res.Lags = nil
				if mark {
					res.Lags = []live.LagMark{{At: at, Spike: true, Link: live.Router, Lost: true, CPU: -1}}
				}
				got := a.liveView(res, v, nil)
				msg := got.Verdict.Title + " " + got.Verdict.Explain
				loss := map[string]string{"ru": "ответ", "en": "repl"}[lang]
				if got.Verdict.ID != v.ID || got.Verdict.Title == calm.Verdict.Title || got.Verdict.Explain == calm.Verdict.Explain || !strings.Contains(strings.ToLower(msg), loss) {
					t.Errorf("mark %t: a stable verdict must acknowledge the missed replies: %s", mark, msg)
				}
				if mark && (!got.Lags[0].Spike || !strings.Contains(strings.ToLower(got.Lags[0].Text), loss) || !strings.Contains(strings.ToLower(strings.Join(got.Extras, " ")), loss)) {
					t.Errorf("loss mark: %+v %v", got.Lags, got.Extras)
				}
				md := report.LiveMarkdown(res, v, tx, true, nil)
				if !strings.Contains(md, got.Verdict.Explain) || !strings.Contains(md, "| router | 2.0 | — | 4 |") || strings.Contains(md, "0.0 ms") || strings.Contains(md, "0.0 мс") {
					t.Errorf("mark %t: missing loss, unexpected peak or inconsistent summary", mark)
				}
				archive, err := report.ParseArchive([]byte(md))
				if err != nil {
					t.Fatal(err)
				}
				if saved := report.ArchiveTable([2]*report.Archive{archive, nil}, tx).Cards[0].Verdict; saved != got.Verdict.Title {
					t.Errorf("archived title %q, want %q", saved, got.Verdict.Title)
				}
			}
			res.Spikes = []live.Episode{{At: at, Link: live.Router, Seconds: 2, HasReply: true, WorstMs: 90}}
			res.Lags = []live.LagMark{{At: at, Spike: true, Link: live.Router, HasReply: true, WorstMs: 112, CPU: -1}}
			got := a.liveView(res, v, nil)
			if got.Verdict.Explain != locales.Fill(tx.Live["brief_delay"], res.Facts) || len(got.Extras) != 1 {
				t.Fatalf("short spike: %+v", got)
			}
			allLinks := map[string]string{"ru": "по всем звеньям", "en": "across all links"}[lang]
			md := report.LiveMarkdown(res, v, tx, true, nil)
			if !strings.Contains(got.Extras[0], allLinks) || !strings.Contains(got.Extras[0], "112") || !strings.Contains(md, got.Extras[0]) || !strings.Contains(md, "| router | 2.0 | 90 | 0 |") {
				t.Errorf("router delay and maximum across the route must stay distinct: %v", got.Extras)
			}
		})
	}
}
