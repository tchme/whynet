package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

func TestLoadReport(t *testing.T) {
	pings := func(ms float64) *live.LoadPings {
		return &live.LoadPings{Median: ms, Samples: []float64{ms, ms, ms, ms, ms, ms}}
	}
	r := &live.LoadResult{Started: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), Budget: 16, VPN: true, Phases: []live.LoadPhase{
		{Name: "idle", State: "ok", Pings: map[string]*live.LoadPings{live.CtlRU: pings(20), live.CtlWorld: pings(37)}},
		{Name: "download", State: "ok", Bytes: 8 << 20, ActiveMs: 1050, Pings: map[string]*live.LoadPings{live.CtlRU: pings(52), live.CtlWorld: pings(81)}},
		{Name: "upload", State: "failed", Status: 403, Pings: map[string]*live.LoadPings{live.CtlRU: pings(500), live.CtlWorld: {Samples: []float64{-1, -1}, Median: -1, Lost: 2}}},
	}}
	v := rules.Verdict{ID: "load_down", Confidence: "likely"}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		view := LoadTable(r, v, tx)
		if view.Title != tx.LoadDiagnoses[v.ID].Title || len(view.Rows) != 3 || len(view.Columns) != 3 || !strings.Contains(view.Note, tx.Live["load_vpn"]) {
			t.Fatalf("%s invalid table %+v", lang, view)
		}
		if view.Rows[1].Pings[0] != "—" || !strings.Contains(view.Rows[1].Pings[1], tx.Decimal("+32.0")) || !view.Rows[2].Warning || strings.Contains(view.Rows[2].Pings[1], "+") {
			t.Fatalf("unavailable paths or failed phases counted: %+v", view.Rows)
		}
		md := LoadMarkdown(r, v, tx, true)
		for _, want := range []string{view.Title, view.Advice, tx.Live["load_failed"], "HTTP 403", "2/2", "speed.cloudflare.com", `"budget_mib": 16`, `"samples_ms":`} {
			if want == "" || !strings.Contains(md, want) {
				t.Fatalf("missing %q (%s)", want, lang)
			}
		}
	}
}
