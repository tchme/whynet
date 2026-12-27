package report

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

// liveResult is the friend's case as the analysis would give it, sized like a 1-hour session.
func liveResult(t0 time.Time) *live.Result {
	res := &live.Result{Input: "185.25.182.77", Server: &probe.Server{IP: netip.MustParseAddr("185.25.182.77")}, Started: t0, Seconds: 3600,
		Facts: map[string]string{"live.router": "unstable", "live.router_kind": "wifi", "live.router_median_ms": "2.0",
			"live.router_p95_ms": "310", "live.router_loss_pct": "3.0", "live.router_periodic_s": "60", "live.seconds": "3600"},
		WiFi:   &live.WiFiSummary{Last: live.WiFi{Signal: 54, RSSI: -71, Channel: 6, Band: "2.4", SSID: "Ivanov_Home"}, AvgSignal: 54, MinSignal: 41, Readings: 360},
		Lags:   []live.LagMark{{At: t0.Add(69 * time.Second), Spike: true, AgoS: 2.5, Link: live.Router, WorstMs: 412}, {At: t0.Add(170 * time.Second)}},
		Local:  map[string]any{"os": "Windows 10 Home 22H2", "public": map[string]string{"ip": "95.24.13.7", "isp": "FLEX-AS", "asn": "AS21453", "country": "RU"}},
		Mask:   map[string]string{"95.24.13.7": "95.24.x.x"},
		Total:  450,
		Errors: map[string]string{"computer": "late"},
	}
	ids := []string{live.Router, live.Beyond, live.CtlRU, live.CtlWorld, live.Target}
	for i, id := range ids {
		l := live.LinkStats{Link: live.Link{ID: id, Addr: netip.AddrFrom4([4]byte{10, 0, 0, byte(i + 1)})}, State: "stable", Median: 4}
		if id == live.Router {
			l.Kind, l.State, l.Own, l.OwnPct = "wifi", "unstable", 40, 6
		}
		res.Links = append(res.Links, l)
	}
	for ttl := 1; ttl <= 30; ttl++ {
		res.Trace = append(res.Trace, live.Hop{TTL: ttl, Addr: "10.1.1." + string(rune('0'+ttl%10)), Sent: 720, Median: float64(ttl)})
	}
	res.Trace[2].Note = "rate_limited"
	for i := range 200 {
		res.Spikes = append(res.Spikes, live.Episode{At: t0.Add(time.Duration(i) * 18 * time.Second), Link: live.Router, Seconds: 1.5, WorstMs: 400})
	}
	// The game stalled too, 260 times in the hour: 200 listed.
	res.Facts["live.frames"], res.Facts["live.frames_stalled"] = "recorded", "true"
	res.Frames = &live.FramesSummary{Exe: "cs2.exe", FrontPct: 96.5, FPSMedian: 143.9, FPSAvg: 141.2, FPSLow1: 61.3, WorstMs: 512, Frames: 497000, StallsTotal: 260, StallsNet: 40, StallsCPU: 12,
		Pauses: []live.Stall{{At: t0.Add(30 * time.Minute), Ms: 4200, CPU: -1}}}
	for i := range 200 {
		res.Frames.Stalls = append(res.Frames.Stalls, live.Stall{At: t0.Add(time.Duration(i) * 17 * time.Second), Ms: 180, CPU: 40})
	}
	res.Lags[0].Stall, res.Lags[0].StallAgoS, res.Lags[0].StallMs = true, 1.5, 180
	for i := range 60 {
		bk := live.Bucket{At: t0.Add(time.Duration(i) * time.Minute), Links: map[string]live.BucketStats{}, FPSMin: 58, Stalls: 4}
		for _, id := range ids {
			bk.Links[id] = live.BucketStats{Min: 1.2, Median: 2.5, Max: 480, Lost: 2}
		}
		res.Buckets = append(res.Buckets, bk)
	}
	return res
}

func TestLiveMarkdown(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 11, 16, 12, 38, 2, 0, time.Local)
	res := liveResult(t0)
	v := rules.Verdict{ID: "live_wifi", Confidence: "high"}
	md := LiveMarkdown(res, v, tx, true, liveResult(t0.Add(-time.Hour)))
	for _, want := range []string{tx.Live["report_title"], tx.Live["report_prompt"], tx.LiveDiagnoses["live_wifi"].Title,
		"обычно 2.0 мс", "Роутер · Wi-Fi", "раз в 60 секунд", "Отметка в 12:39:11. Пинг подскочил за 2,5 с до отметки (Роутер · Wi-Fi). Максимальный пинг по всем звеньям — 412 мс.", "Отметка в 12:40:52 — за 10 секунд до неё сеть не скакала.",
		tx.Live["note_rate_limited"], "…и ещё 250.", tx.Live["report_compare"], "[wifi-name]", "95.24.x.x", "````json",
		"Ещё у игры (cs2.exe) замирала картинка: замираний — 260, самый долгий кадр — 512 мс.", "## " + tx.Live["report_frames"],
		"game: cs2.exe", "60 more not listed", "У игры за 1,5 с до отметки замер кадр — на 180 мс.", "game frame stall: true (1.5 s before, 180 ms)",
		"| game min fps | stalls |", "| 58 | 4 |", "12:38:02.0", "Pauses over 2 s"} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, private := range []string{"Ivanov_Home", "95.24.13.7"} {
		if strings.Contains(md, private) {
			t.Errorf("hidden report leaks %q", private)
		}
	}
	if !strings.Contains(LiveMarkdown(res, v, tx, false, nil), "Ivanov_Home") {
		t.Error("hide=false lost the Wi-Fi name")
	}
	// A 1-hour session with the comparison stays small enough to drop into a chat.
	if n := len(md); n > 150<<10 {
		t.Errorf("1-hour report with a comparison is %d KB", n>>10)
	}
	// A recording that broke off says so under any verdict, and the report names the second.
	res.Frames.EndS = 754
	if cut := LiveExtras(tx, res, "live_pc_frames"); !strings.Contains(strings.Join(cut, "\n"), "прервалась на 12:34") {
		t.Errorf("no line about the break: %v", cut)
	}
	if md := LiveMarkdown(res, v, tx, true, nil); !strings.Contains(md, "broke off at 754.0 s") {
		t.Error("the report does not name the break")
	}
	res.Frames.EndS = 0
	// The computer's verdict says it all: no extra frames line. Frames asked for but declined: a line why.
	if pc := LiveExtras(tx, res, "live_pc_frames"); strings.Contains(strings.Join(pc, "\n"), "cs2.exe") {
		t.Errorf("extras repeat the verdict: %v", pc)
	}
	res.Frames, res.Facts["live.frames"] = nil, "declined"
	if md := LiveMarkdown(res, v, tx, true, nil); !strings.Contains(md, tx.Live["frames_declined"]) || !strings.Contains(md, "not recorded: declined") {
		t.Error("declined frames: no line why")
	}
	if got := LiveFileName(res, true); got != "whynet-stability-185.25.182.77-2026-11-16-123802.md" {
		t.Errorf("LiveFileName = %s", got)
	}
	if got := LiveFileName(&live.Result{Started: t0}, true); got != "whynet-stability-chain-2026-11-16-123802.md" {
		t.Errorf("LiveFileName without a server = %s", got)
	}
}

func TestLiveEpisodeEvidenceInReport(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
		v := rules.Verdict{ID: "live_stable", Confidence: "high"}
		res := &live.Result{Started: start, Seconds: 180, Facts: map[string]string{"live.seconds": "180"}, Links: []live.LinkStats{{Link: live.Link{ID: live.Router}, Sent: 360}}}
		old := strings.Replace(LiveMarkdown(res, v, tx, true, nil), `"spikes_total": 0,`, "", 1)
		if strings.Contains(old, `"spikes_total"`) {
			t.Fatal("expected a legacy report without an episode counter")
		}
		a, err := ParseArchive([]byte(old))
		if err != nil {
			t.Fatal(err)
		}
		if a.card(tx).Verdict != tx.LiveDiagnoses[v.ID].Title {
			t.Error("early report acquired a new diagnosis")
		}

		res.Total = 1
		res.Spikes = []live.Episode{{At: start, Link: live.CtlRU, Lost: 1, Seconds: 1, HasReply: true, WorstMs: 85}}
		res.Lags = []live.LagMark{{At: start, Spike: true, Link: live.CtlRU, Lost: true, HasReply: true, CPU: -1}}
		md := LiveMarkdown(res, v, tx, true, nil)
		elsewhere := locales.Fill(tx.Live["lag_elsewhere"], map[string]string{"ms": "0.0"})
		if !strings.Contains(md, elsewhere) || !strings.Contains(md, "| ctl_ru | 1.0 | 85 | 1 |") {
			t.Errorf("%s: lost real zero on another link or mixed-episode peak", lang)
		}
		res.Total = 201
		res.Spikes[0].Lost = 0
		res.Facts["live.episode_loss"] = "true"
		if d := LiveDiagnosis(tx, res, v.ID); d.Explain != tx.Live["brief_loss"] {
			t.Errorf("%s: missed a loss outside the retained episodes", lang)
		}
		if d := LiveDiagnosis(tx, res, "live_partial"); d != tx.LiveDiagnoses["live_partial"] {
			t.Errorf("%s: changed another verdict", lang)
		}
	}
}

func TestLivePrivateInputAndEscapedSSID(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	res := liveResult(time.Now())
	res.Input = "https://login:password@example.org/play?ticket=DEMO#fragment"
	res.WiFi.Last.SSID = "My\"Home"

	res.Mask["true"] = "[user-name]"
	md := LiveMarkdown(res, rules.Verdict{}, tx, true, nil)
	for _, secret := range []string{"password", "DEMO", "fragment", "My\"Home", "My\\\"Home"} {
		if strings.Contains(md, secret) {
			t.Errorf("exposed %s", secret)
		}
	}
	_, raw, _ := strings.Cut(md, "````json\n")
	raw, _, _ = strings.Cut(raw, "````")
	if !json.Valid([]byte(raw)) || !strings.Contains(raw, "https://example.org/play") || !strings.Contains(raw, "[wifi-name]") {
		t.Fatal("invalid or unmasked evidence")
	}
	if !strings.Contains(LiveMarkdown(res, rules.Verdict{}, tx, false, nil), "ticket=DEMO") {
		t.Fatal("raw input was changed")
	}
}

func TestLiveMissingAndSilent(t *testing.T) {
	tx, err := locales.Load("en")
	if err != nil {
		t.Fatal(err)
	}
	res := liveResult(time.Now())
	res.Links[2].State = "unmeasured"
	res.Links[3].State, res.Links[3].Sent, res.Links[3].Lost, res.Links[3].LossPct = "silent", 10, 10, 100
	md := LiveMarkdown(res, rules.Verdict{}, tx, true, nil)
	if !strings.Contains(md, tx.Live["unmeasured"]+" | — | — | — | — | — |") || !strings.Contains(md, "silent | — | — | — | 100.0 % |") {
		t.Error("missing probes must be distinct from actual timeouts")
	}
}
