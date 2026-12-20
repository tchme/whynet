package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestToolTablesAndEvidence(t *testing.T) {
	when := time.Date(2026, 1, 7, 23, 59, 57, 0, time.Local)
	recovered := 6
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			id       string
			data     inspect.Result
			contains []string
		}{
			{"watch_pattern", inspect.Result{Kind: "monitor", Monitor: &live.Monitoring{Started: when, Samples: 62, Seconds: 63, Period: 15, PeriodKind: "external", Repeated: 3, Gaps: 1,
				Incidents: []live.Incident{{Start: 2, Restored: &recovered, Kind: "external", Router: live.Reach{Replies: 4}, RU: live.Reach{Misses: 4}}, {Start: 22, Kind: "dns"}}}},
				[]string{"23:59:59", "00:00:03", "4/4", "0/4", "00:00:19", tx.Tools["kind_dns"], `"interval_s": 15`}},
			{"log_link", inspect.Result{Kind: "journal", Journal: &inspect.Journal{Hours: 24, Coverage: map[string]string{"network": "ok", "dhcp": "denied"}, Entries: []inspect.JournalEntry{
				{At: when, Source: "network", ID: 10001, Kind: "disconnected", AfterWake: true}, {At: when.Add(time.Minute), Source: "network", ID: 10000, Kind: "connected"}}}},
				[]string{tx.Tools["near_wake"], tx.Tools["log_denied"], tx.Tools["event_disconnected"], `"event_id": 10001`}},
			{"series_mixed", inspect.Result{Kind: "series", Series: &inspect.Series{Host: "example.com", Requested: 10, Success: 1, Timeouts: 1, MedianMs: 133, WorstMs: 4000, Attempts: []inspect.Attempt{
				{Number: 1, IP: "8.8.8.8", Stage: "ok", Status: 200, TotalMs: 133}, {Number: 2, IP: "1.1.1.1", Stage: "tls", Timeout: true, TotalMs: 4000}}}},
				[]string{"example.com", "8.8.8.8 (1/1)", "1.1.1.1 (0/1)", tx.Tools["timed_out"], tx.Tools["stage_tls"], `"median_success_ms": 133`}},
		} {
			r := &c.data
			r.Started = when
			v := rules.Verdict{ID: c.id, Confidence: "likely"}
			view := ToolTable(r, v, tx)
			if view.Title == "" || view.Advice == "" || view.Note == "" || len(view.Summary) < 2 || len(view.Rows) != 2 {
				t.Fatalf("%s %+v", c.id, view)
			}
			if r.Kind == "journal" && view.Rows[0][2] != "10000" {
				t.Fatal("journal ordering")
			}
			for _, row := range append(view.Rows, view.Columns) {
				if len(row) != len(view.Columns) {
					t.Error("wrong columns")
				}
				for _, cell := range row {
					if cell == "" || strings.Contains(cell, "{") {
						t.Errorf("incomplete cell %q", cell)
					}
				}
			}
			md := ToolMarkdown(r, v, tx, true)
			for _, needle := range append(c.contains, view.Title, view.Explain, view.Advice, view.Note, tx.Tools["prompt"], c.id) {
				if needle == "" || !strings.Contains(md, needle) {
					t.Errorf("%s %s missing %q", lang, c.id, needle)
				}
			}
			if !strings.HasPrefix(ToolFileName(r), "whynet-"+r.Kind+"-") || strings.Contains(ToolFileName(r), "example.com") {
				t.Fatal("bad filename")
			}
			if strings.Contains(strings.Join(view.Summary, " "), "{") {
				t.Fatal("placeholder left", view.Summary)
			}
		}
	}
}

func TestTimelineAndDownloadReport(t *testing.T) {
	busy := 94
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		a := &probe.AppActivity{Profile: "steam", Timeline: &probe.SteamTimeline{Polls: 44, TCPAtS: []float64{2.1, 2.1}, Events: []probe.SteamChange{
			{AtS: 0, Asset: "hero", Kind: "present"}, {AtS: 0, Asset: "icon", Kind: "missing"}, {AtS: 2.5, Asset: "icon", Kind: "appeared"}, {AtS: 3, Asset: "icon", Kind: "settled"}}},
			Marks: []probe.AppMark{{AtS: 1}, {AtS: 7}, {AtS: 8}}, Samples: []probe.AppSample{{AtS: 4, Window: "timeout"}, {AtS: 5, Window: "ok"}}, Steam: &probe.SteamActivity{TLSAtS: []float64{3.2}},
		}
		v := steamTimeline(tx, a)
		summary := strings.Join(v.Summary, " ")
		for _, s := range []string{tx.Decimal("6.0"), tx.Decimal("4.0"), tx.App["timeline_odd"]} {
			if !strings.Contains(summary, s) {
				t.Fatal(summary)
			}
		}
		last := ""
		for _, row := range v.Rows {
			if row[0] < last {
				t.Fatal("timeline out of order")
			}
			last = row[0]
		}
		r := &probe.AppResult{Activity: a}
		md := AppMarkdown(r, rules.Verdict{ID: "app_delay_unclear", Confidence: "likely"}, tx, true)
		for _, s := range []string{v.Title, tx.App["timeline_tcp"] + " × 2", tx.App["timeline_tls"], tx.App["timeline_timeout"], v.Note, `"tcp_at_s"`} {
			if s == "" || !strings.Contains(md, s) {
				t.Errorf("%s missing %s", lang, s)
			}
		}
		a.Timeline.Events = append(a.Timeline.Events, probe.SteamChange{AtS: 5, Asset: "icon", Kind: "removed"})
		if v := steamTimeline(tx, a); len(v.Summary) != 2 {
			t.Fatal("calculated lead for removed file", v.Summary)
		}
		a.Timeline = nil
		a.Download = &probe.DownloadResult{State: "recorded", Peak: 12 << 20, Samples: []probe.DownloadSample{
			{End: 2, CPU: -1, Rate: 12 << 20}, {End: 3, CPU: 93, Rate: 0, Disk: &probe.DiskRate{Busy: &busy}}},
			Pauses: []probe.DownloadPause{{From: 2, To: 4, Before: 12 << 20, Disk: 2}}}
		down := downloadTable(tx, a.Download)
		if down.Rows[0][2] != "—" || down.Rows[1][3] != "94%" || down.Series[2][0] != -1 || !down.Pauses[1] || down.Pauses[0] {
			t.Fatalf("missing counter displayed as zero: %+v", down)
		}
		md = AppMarkdown(r, rules.Verdict{ID: "app_download_disk", Confidence: "likely"}, tx, true)
		for _, s := range []string{down.Title, tx.App["download_disk_match"], `"receive_bps": 12582912`, down.Note} {
			if !strings.Contains(md, s) {
				t.Errorf("%s missing %s", lang, s)
			}
		}
		a.Download.State = "declined"
		if v := downloadTable(tx, a.Download); len(v.Rows) > 0 || v.Summary[0] != tx.App["download_declined"] {
			t.Fatal("permission denial reported as zero", v)
		}
	}
}

func TestNextBudgetOnlyForShortSuccessfulTransfer(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		budget, next int
		status, id   string
	}{
		{16, 64, "ok", "load_partial"}, {64, 256, "short", "load_partial"}, {256, 0, "short", "load_partial"},
		{16, 0, "failed", "load_partial"}, {16, 0, "ok", "load_gateway"}, {17, 0, "ok", "load_partial"},
	} {
		r := &live.LoadResult{Budget: c.budget, Phases: []live.LoadPhase{{Name: "idle", State: "ok"}, {Name: "download", State: c.status}, {Name: "upload", State: "short"}}}
		base := &live.LoadPings{Median: 30, Samples: []float64{29, 30, 31, 30, 27}}
		r.Phases[0].Pings = map[string]*live.LoadPings{live.CtlRU: base, live.CtlWorld: base}
		r.Phases[1].Bytes = int64(c.budget) << 19
		r.Phases[2].Bytes = int64(c.budget) << 19
		if got := LoadTable(r, rules.Verdict{ID: c.id}, tx).NextBudget; got != c.next {
			t.Errorf("%+v => %d", c, got)
		}
		r.Phases[2].Bytes--
		if canExtendTransfer(r) {
			t.Fatal("did not consume the limit")
		}
		r.Phases[2].Bytes++
		delete(r.Phases[0].Pings, live.CtlRU)
		if canExtendTransfer(r) {
			t.Fatal("bad baseline")
		}
	}
}
