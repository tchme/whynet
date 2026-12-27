package main

import (
	"strconv"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/locales"
)

func TestCompareRatesAcrossDurations(t *testing.T) {
	sample := func(seconds, count int) *live.Result {
		return &live.Result{
			Seconds: seconds,
			Links:   []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, Sent: 2 * seconds, Events: count}},
			Frames:  &live.FramesSummary{Exe: "game.exe", FrontPct: 100, StallsTotal: count},
		}
	}
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			a := App{t: tx}
			const (
				better = -1
				same   = 0
				worse  = 1
			)
			check := func(name string, x, y *live.Result, spikes, stalls int) {
				t.Helper()
				c := a.compare(x, y)
				if c == nil || len(c.Rows) != 5 {
					t.Fatalf("%s: incomplete comparison: %+v", name, c)
				}
				row := func(i, before, after, want int) {
					t.Helper()
					r := c.Rows[i]
					if r.Before != strconv.Itoa(before) || r.After != strconv.Itoa(after) || r.Better != (want == better) || r.Worse != (want == worse) {
						t.Errorf("%s: got %+v, want counts %d and %d, better=%v worse=%v", name, r, before, after, want == better, want == worse)
					}
				}
				row(2, x.Links[0].Events, y.Links[0].Events, spikes)
				row(4, x.Frames.StallsTotal, y.Frames.StallsTotal, stalls)
			}
			long, short := sample(600, 6), sample(60, 2)
			check("more per minute", long, short, worse, worse)
			check("fewer per minute", short, long, better, better)
			check("equal rates", long, sample(100, 1), same, same)
			check("same duration", long, sample(600, 2), better, better)
			check("no events", long, sample(60, 0), better, better)
			check("rates round to the same tenth", long, sample(599, 6), worse, worse)

			// Seconds is truncated and FrontPct is rounded. One extra 500 ms tick matters.
			extra := sample(600, 6)
			extra.Links[0].Sent++
			extra.Frames.FrontTime = 600*time.Second + 500*time.Millisecond
			check("half second", extra, long, worse, worse)
			for i, key := range map[int]string{2: "row_spikes", 4: "row_stalls"} {
				want := tx.Live[key] + " (" + tx.Decimal("600.5") + " " + tx.UI["sec"] + " → 600 " + tx.UI["sec"] + ")"
				if got := a.compare(extra, long).Rows[i].Label; got != want {
					t.Errorf("periods: got %q, want %q", got, want)
				}
			}

			partial := sample(600, 2)
			partial.Frames.FrontPct = 10
			partial.Frames.Exe = "GAME.EXE"
			check("game in front for a minute", long, partial, better, worse)
			equal := sample(400, 2)
			equal.Frames.FrontPct = 50
			check("same freeze rate while in front", long, equal, better, same)
			partial.Links[0].Sent = 120
			check("one minute of measured pings", long, partial, worse, worse)
			partial.Frames.Exe = "other.exe"
			check("different game", long, partial, worse, same)
			partial.Frames.Exe = ""
			check("unknown game", long, partial, worse, same)
			partial.Frames.Exe = "game.exe"
			partial.Frames.FrontPct = 0
			check("unknown foreground time", long, partial, worse, same)
			partial.Frames.FrontPct = 100
			partial.Seconds = 0
			check("unknown duration", long, partial, same, same)

			fault := sample(600, 2)
			fault.Errors = map[string]string{"frames": "callback failed"}
			check("frame error after", long, fault, better, same)
			check("frame error before", fault, long, worse, same)
			fault.Errors = map[string]string{"wifi": "unavailable"}
			check("unrelated error", long, fault, better, better)

			silent := sample(60, 120)
			silent.Links[0].Lost = silent.Links[0].Sent
			silent.Links[0].LossPct = 100
			check("no replies", long, silent, same, worse)
			if !a.compare(long, silent).Rows[3].Worse {
				t.Error("a measured loss increase disappeared")
			}
		})
	}
}
