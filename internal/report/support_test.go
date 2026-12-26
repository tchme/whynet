package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestSupportLetterNumbersAndPrivacy(t *testing.T) {
	start := time.Date(2026, 1, 1, 23, 59, 48, 0, time.FixedZone("x", 5*3600))
	closed := 15
	r := &inspect.Result{Started: start, Kind: "monitor", Monitor: &live.Monitoring{
		Started: start, Seconds: 240, Samples: 175, RU: live.Reach{Replies: 172, Misses: 3}, Router: live.Reach{Replies: 175},
		MinutesSeen: []live.Minute{{Router: live.Reach{Replies: 60}, RU: live.Reach{Misses: 3}}, {}},
		Incidents:   []live.Incident{{Kind: "external", Start: 12, Checks: 3, Restored: &closed, Router: live.Reach{Replies: 3}}, {Kind: "dns", Start: 39}},
	}, Service: &inspect.ServiceWatch{Host: "personal.invalid"}}
	for _, lang := range []string{"ru", "en"} {
		tx, _ := locales.Load(lang)
		letter := MonitorLetter(tx, r)
		html, err := letter.HTML()
		if err != nil || len(letter.Charts) != 2 || letter.Charts[1].Peak != 3 || letter.Charts[1].Samples[1].Value != -1 || !strings.Contains(html, "00:00:00 – 00:00:03") || !strings.Contains(letter.Text, "+05:00") || !strings.Contains(html, "height:100%") {
			t.Fatal(err, html)
		}
		if strings.Contains(html, "personal") || strings.Contains(html, "ZgotmplZ") || strings.Contains(html, "<script") || strings.Contains(html, "{n}") || strings.Contains(html, "https://") {
			t.Fatal(html)
		}
		game := &live.Result{Input: "private text", Started: start, Seconds: 70, Links: []live.LinkStats{{Link: live.Link{ID: live.Target, Name: "hidden"}, Sent: 100}, {Link: live.Link{ID: live.Router}, Sent: 35, Lost: 1, Worst: 42}}, Buckets: []live.Bucket{{At: start, Links: map[string]live.BucketStats{live.Router: {Max: 42}}}}}
		g := GameLetter(tx, game)
		if g == nil || strings.Contains(g.Text, "hidden") || strings.Contains(g.Text, "private") || len(g.Charts) != 1 || g.Charts[0].Peak != 42 || !strings.Contains(g.Text, "35") {
			t.Fatal(g)
		}
	}
}

func TestSupportLetterListsFirstIntervals(t *testing.T) {
	m := &live.Monitoring{Started: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), Seconds: 600, Samples: 600}
	for i := range 9 {
		end := i*60 + 1
		m.Incidents = append(m.Incidents, live.Incident{Kind: "external", Start: i * 60, Checks: 1, Restored: &end})
	}
	for lang, count := range map[string]string{"ru": "8 из 9", "en": "8 of 9"} {
		tx, _ := locales.Load(lang)
		letter := MonitorLetter(tx, &inspect.Result{Monitor: m})
		if !strings.Contains(letter.Text, count) || !strings.Contains(letter.Text, "10:07:00") || strings.Contains(letter.Text, "10:08:00") {
			t.Fatal(letter.Text)
		}
	}
}

func TestSupportLetterNoUnmeasuredClaims(t *testing.T) {
	tx, _ := locales.Load("en")
	unmeasured := &live.Result{Started: time.Now(), Seconds: 20, Links: []live.LinkStats{{Link: live.Link{ID: live.Target}, Sent: 200}}}
	if GameLetter(tx, unmeasured) != nil {
		t.Fatal("no shareable control measurement")
	}
	r := &inspect.Result{Monitor: &live.Monitoring{Started: time.Now(), Seconds: 5, Samples: 5}, Service: &inspect.ServiceWatch{Stopped: "unfinished"}, Facts: map[string]string{"watch.service_partial": "true"}}
	letter := MonitorLetter(tx, r)
	if strings.Contains(letter.Text, "0 of 0") || !strings.Contains(letter.Text, tx.Tools["letter_limited"]) {
		t.Fatal(letter.Text)
	}
}
func TestExtraTablesAndReportMasking(t *testing.T) {
	at := time.Now()
	transfer := live.Transfer{Rank: 3, Name: "private-name.exe", Down: 100000, Up: 250000}
	r := &inspect.Result{Kind: "monitor", Started: at, Monitor: &live.Monitoring{Started: at, SlowCount: 1}, Combined: &probe.Timeline{Partial: true, Events: []probe.TimedEvent{{At: at, Source: "app", Kind: "udp"}, {At: at, Source: "windows", Kind: "reset", Detail: "ndis", Value: 10400}, {At: at, Source: "network", Kind: "signal", Value: 32}}},
		Traffic: &live.TrafficSummary{State: "recorded", Seconds: 8, Average: []live.Transfer{transfer}, Windows: []live.TrafficWindow{{TrafficPoint: live.TrafficPoint{At: at, Kind: "spike"}, Apps: []live.Transfer{transfer}}}},
		Service: &inspect.ServiceWatch{Host: "example.org", Stopped: "limit", Samples: []inspect.ServiceSample{{At: at, Attempt: inspect.Attempt{Status: 429, Stage: "http"}}}}}
	for _, lang := range []string{"ru", "en"} {
		tx, _ := locales.Load(lang)
		v := rules.Verdict{ID: "watch_service_partial", Confidence: "likely"}
		view := ToolTable(r, v, tx)
		if len(view.Tables) != 4 {
			t.Fatal(view.Tables)
		}
		ui, _ := json.Marshal(view)
		if !strings.Contains(string(ui), "private-name.exe") {
			t.Fatal("missing local label")
		}
		for _, hidden := range []bool{false, true} {
			s := ToolMarkdown(r, v, tx, hidden)
			if strings.Contains(s, "private-name") || strings.Contains(s, "{link}") || !strings.Contains(s, "#3") || !strings.Contains(s, "10400") || !strings.Contains(s, "429") || !strings.Contains(s, "32%") {
				t.Fatal(s)
			}
		}
	}
}

func TestSupportLetterZeroPing(t *testing.T) {
	tx, _ := locales.Load("en")
	game := &live.Result{Started: time.Now(), Seconds: 15,
		Links: []live.LinkStats{{Link: live.Link{ID: live.Router}, Sent: 3, Lost: 2}},
		Buckets: []live.Bucket{
			{Links: map[string]live.BucketStats{live.Router: {Max: 0, Lost: 1}}},
			{Links: map[string]live.BucketStats{live.Router: {NoReplies: true, Lost: 1}}},
			{},
		},
	}
	g := GameLetter(tx, game)
	if len(g.Charts) != 1 || g.Charts[0].Samples[0].Value != 0 || g.Charts[0].Samples[1].Value != -1 || g.Charts[0].Samples[2].Value != -1 {
		t.Errorf("a measured zero must differ from a missing interval: %+v", g.Charts)
	}
}
