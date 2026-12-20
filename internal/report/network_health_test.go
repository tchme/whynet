package report

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"whynet/internal/health"
	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestGatewaySummaryWithLocalEcho(t *testing.T) {
	r := windowsSample()
	d := r.Evidence("health_loss", "echo").(*health.EchoSeries)
	d.SubMS = true
	d.Peers[0].Missed, d.Peers[0].Replies, d.Peers[0].Worst = 1, 11, 95000
	d.Peers[1].Worst = 160000
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		v := HealthNetwork(r, nil, tx, false)
		if !strings.Contains(v[0].Summary, "1/12") || strings.Contains(v[0].Summary, "/24") || !strings.Contains(v[1].Summary, tx.Tools["gateway"]) || !strings.Contains(v[1].Summary, "95") || strings.Contains(v[1].Summary, "160") {
			t.Errorf("%s: %s / %s", lang, v[0].Summary, v[1].Summary)
		}
	}
}

func windowsSample() *health.Result {
	when := time.Date(2026, 12, 17, 14, 30, 0, 0, time.Local)
	r := &health.Result{Started: when, Seconds: 8.1}
	echo := &health.EchoSeries{Times: []time.Time{when}}
	for i, id := range []string{"gateway", "ru", "world"} {
		echo.Peers[i] = health.EchoPeer{ID: id, Sent: 12, Replies: 12, Median: 700, Worst: 32000, Spikes: 1, Points: []health.EchoPoint{{State: "ok", US: 32000, Spike: true}}}
	}
	dns := []health.DNSRun{{Index: 1, Address: "192.0.2.77", Attempts: []health.NetAttempt{{State: "ok", MS: 8}, {State: "timeout"}}, Replies: 1, Timeouts: 1, Worst: 8}}
	apps := &live.TrafficSummary{State: "recorded", Seconds: 5, Average: []live.Transfer{{Rank: 1, Name: "PrivateClient.exe", Down: 100_000, Up: 19000}}}
	activity := &health.LinkActivity{PeakDown: 1_000_000, PeakUp: 50_000, Samples: []health.LinkSample{{At: when, Down: 1_000_000, Up: 50_000, DownLink: 1_000_000_000}}, Apps: apps}
	events := &inspect.Journal{Hours: 24, Coverage: map[string]string{"dns": "ok"}, Entries: []inspect.JournalEntry{{At: when, Kind: "dns_timeout", Source: "dns", ID: 1014, AfterWake: true}}}
	paths := []health.PacketPath{
		{ID: "ru", Largest: 1450, TooBig: 1500, Tests: []health.PacketTest{{Bytes: 1450, State: "ok"}, {Bytes: 1500, State: "too_big"}}},
		{ID: "world", Largest: 1500, Tests: []health.PacketTest{{Bytes: 1450, State: "ok"}, {Bytes: 1500, State: "ok"}}},
	}
	ips := &health.Families{Has4: true, OK4: 1, Rows: []health.FamilyPair{{IPv4: "1.1.1.1", IPv6: "2606:4700:4700::1111", Four: health.NetAttempt{State: "ok", MS: 7}, Six: health.NetAttempt{State: "absent"}}}}
	assets := []inspect.CDNSample{
		{Host: "shared.fastly.steamstatic.com", Kind: "cover", Attempts: []inspect.Attempt{{Stage: "tcp", Timeout: true}, {Stage: "ok", Status: 206, TotalMs: 88}}},
		{Host: "cdn.cloudflare.steamstatic.com", Kind: "icon", Attempts: []inspect.Attempt{{Stage: "ok", Status: 200}}},
		{Host: "shared.akamai.steamstatic.com", Kind: "cover", Attempts: []inspect.Attempt{{Stage: "ok", Status: 206}}},
		{Host: "cdnjs.cloudflare.com", Kind: "script", Attempts: []inspect.Attempt{{Stage: "standin"}}},
		{Host: "cdn.jsdelivr.net", Kind: "script", Attempts: []inspect.Attempt{{Stage: "ok", Status: 200}}},
	}
	add := func(id, key string, val any, facts map[string]string) {
		s := probe.Step{ID: "health_" + id, Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
		for k, v := range facts {
			s.Facts["health."+k] = v
		}
		if key != "" {
			s.Evidence[key] = val
		}
		if id == "cdn" {
			s.Status = "warn"
		}
		r.Steps = append(r.Steps, s)
	}
	add("loss", "echo", echo, map[string]string{"ru_sent": "12", "ru_missed": "0"})
	add("ping", "", nil, map[string]string{"ru_median_ms": "1", "ru_spikes": "1", "ping_varied": "true", "ping_spikes": "3", "paired_spikes": "1"})
	add("dns_series", "resolvers", dns, map[string]string{"dns_series_ok": "1", "dns_series_requests": "2", "dns_series_mixed": "1", "dns_intermittent": "true"})
	add("traffic", "traffic", activity, map[string]string{"peak_down_kbps": "8000", "peak_up_kbps": "400"})
	add("events", "journal", events, map[string]string{"journal_sources": "1", "journal_entries": "1", "journal_dns": "1", "journal_dhcp": "0", "journal_adapter": "0", "journal_after_wake": "0", "journal_disconnects": "0"})
	add("path_mtu", "paths", paths, map[string]string{"df_ru": "1450", "df_world": "1500", "df_rejected": "true"})
	add("families", "comparisons", ips, map[string]string{"tcp4_ok": "1", "tcp_pairs": "1"})
	add("cdn", "assets", assets, map[string]string{"cdn_total": "5", "cdn_ok": "4", "cdn_standins": "1", "cdn_steam": "3"})
	return r
}

func TestHealthNetworkSharedTablesAndSavedPrivacy(t *testing.T) {
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		r := windowsSample()
		r.Steps = append(r.Steps, probe.Step{ID: "health_mtu", Status: "ok", Facts: map[string]string{"health.mtu_adapter": "Local adapter", "health.adapter_fallback": "true"}})
		finds := rules.MatchAll(rs, r.Facts())
		views := HealthNetwork(r, finds, tx, true)
		if len(views) != 8 || views[1].Status != "warn" || views[7].Status != "warn" {
			t.Fatal(views)
		}
		for i, a := range views {
			switch a.ID {
			case "health_loss", "health_ping", "health_path_mtu", "health_traffic":
				if len(a.Tables) == 0 || !strings.Contains(strings.Join(a.Tables[0].Summary, " "), "Local adapter") || tx.Health["n_adapter_fallback"] == "" || !strings.Contains(a.Tables[0].Note, tx.Health["n_adapter_fallback"]) {
					t.Errorf("missing adapter context: %v", a)
				}
			}
			if a.ID != health.NetworkAreas[i] || len(a.Tables) == 0 || a.Summary == "" || a.Title == "" {
				t.Error(a)
			}
			for _, table := range a.Tables {
				if table.Title == "" || table.Note == "" || len(table.Rows) == 0 {
					t.Errorf("%s: %+v", a.ID, table)
				}
				for _, row := range table.Rows {
					if len(row) != len(table.Columns) || slices.Contains(row, "") || slices.Contains(table.Columns, "") {
						t.Error(a.ID, row)
					}
				}
			}
		}
		local, _ := json.Marshal(views)
		raw, _ := json.Marshal(r)
		for _, want := range []string{"192.0.2.77", "PrivateClient.exe"} {
			if !strings.Contains(string(local), want) || strings.Contains(string(raw), want) {
				t.Errorf("local vs. raw %s", want)
			}
		}
		for _, hide := range []bool{false, true} {
			md := HealthMarkdown(r, finds, nil, r, finds, tx, hide)
			for _, want := range []string{tx.Health["n_title"], tx.Health["n_after"], tx.Health["n_standin"], tx.Health["n_too_big"], "206", "1014", "Steam 3/3", "1450", "1500", "↑", tx.Tools["near_wake"], tx.Tools["traffic_title"], tx.Health["n_absent"]} {
				if want == "" || !strings.Contains(md, want) {
					t.Errorf("%s: missing %q in saved report", lang, want)
				}
			}
			for _, no := range []string{"192.0.2.77", "PrivateClient.exe", "{health.", "{target}", "{time}", "{replies}", "{n}", "{size}", "{dns}", "{wake}", "{off}", "{hours}"} {
				if strings.Contains(md, no) {
					t.Errorf("unexpected %q in %s report", no, lang)
				}
			}
			a, err := ParseArchive([]byte(md))
			if err != nil || a.kind != "health" {
				t.Fatalf("open report: %v", err)
			}
			v := ArchiveTable([2]*Archive{a, a}, tx)
			if v.Table == nil || v.Cards[0].Repeat == nil || v.Cards[0].Repeat.Kind != "health" {
				t.Fatal(v)
			}
			metrics := map[string]string{}
			for _, entry := range v.Cards[0].metrics {
				metrics[entry.key] = entry.value
			}
			for key, want := range map[string]string{"ru_missed": "0/12", "ru_spikes": "1", "dns_series_ok": "1/2", "peak_down_kbps": tx.Decimal("8.00"), "journal_entries": "1", "df_ru": "1450", "tcp4_ok": "1/1", "cdn_ok": "4/5", "cdn_steam": "3/3", "tcp6_ok": ""} {
				if metrics["windows."+key] != want {
					t.Errorf("%s metric %s=%q want %q", lang, key, metrics["windows."+key], want)
				}
			}
			if !strings.HasPrefix(metrics["step.health_ping"], tx.Tools["archive_warn"]) {
				t.Error("saved advice shows as successful")
			}
		}
	}
}

func TestUnavailableReadingsStayUnmeasured(t *testing.T) {
	tx, _ := locales.Load("ru")
	if HealthNetwork(&health.Result{}, nil, tx, true) != nil {
		t.Fatal("unexpected data for an older report")
	}
	r := &health.Result{Started: time.Now()}
	for _, id := range health.NetworkAreas {
		r.Steps = append(r.Steps, probe.Step{ID: id, Status: "error"})
	}
	for _, v := range HealthNetwork(r, nil, tx, true) {
		if v.Status != "error" || v.Summary != tx.Health["n_no_data"] || v.Tables[0].Summary[1] != tx.Health["area_incomplete"] {
			t.Fatal(v)
		}
	}
	r = windowsSample()
	p := r.Evidence("health_loss", "echo").(*health.EchoSeries)
	p.Peers[1] = health.EchoPeer{ID: "ru", Sent: 12, Missed: 12}
	p.Peers[2] = health.EchoPeer{ID: "world", Sent: 0, Unknown: 12}
	v := HealthNetwork(r, nil, tx, true)[0]
	rows := v.Tables[0].Rows
	if rows[1][2] != tx.Health["n_silent"] || rows[2][2] != "—" || strings.Contains(v.Summary, "100%") {
		t.Fatal(v, rows)
	}
}

func TestIPv6FindingColorsBothViewsOfThePairedProbe(t *testing.T) {
	finds := []rules.Rule{{Area: "health_ipv6", Kind: "advice", ID: "health_ipv6_broken"}}
	for _, id := range []string{"health_ipv6", "health_families"} {
		if got := AreaStatus(probe.Step{ID: id, Status: "ok"}, finds); got != "warn" {
			t.Error(id, got)
		}
	}
	if got := AreaStatus(probe.Step{ID: "health_cdn", Status: "ok"}, finds); got != "ok" {
		t.Error(got)
	}
}

func TestArchivedMetricsSkipInvalidValues(t *testing.T) {
	tx, _ := locales.Load("en")
	for _, bad := range []string{"-7", "4", "unknown", "<script>", "3/3", "0000000000000000000000000000000001234"} {
		v := new(ArchiveCard)
		v.windowsMetrics(tx, archiveStep{ID: "health_families", Facts: archiveMap[string]{"health.tcp_pairs": "3", "health.tcp6_ok": bad}})
		if len(v.metrics) != 0 {
			t.Fatal(v.metrics)
		}
	}
}

func TestArchivedHealthPreservesProblemOnPartialStep(t *testing.T) {
	tx, _ := locales.Load("ru")
	ruleset, _ := rules.LoadHealth()
	s := probe.Step{ID: "health_hosts", Status: "warn", Facts: map[string]string{
		"health.hosts": "ok", "health.hosts_stale_found": "true", "health.hosts_unchecked": "1",
	}}
	fs := rules.MatchAll(ruleset, s.Facts)
	r := &health.Result{Started: time.Now(), Steps: []probe.Step{s}}
	saved, err := ParseArchive([]byte(HealthMarkdown(r, fs, nil, nil, nil, tx, true)))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.saved.health) == 0 {
		t.Fatal("missing finding")
	}
	for _, finding := range saved.saved.health {
		if finding.When != nil || finding.Fix != "" {
			t.Fatal("retained rule predicate or repair", finding.ID)
		}
	}
	card := saved.card(tx)
	if card.issues["step.health_hosts.fail"] == "" || card.issues["step.health_hosts.warn"] != "" {
		t.Fatal(card.issues)
	}
	for _, m := range card.metrics {
		if m.key == "step.health_hosts" {
			if m.value != tx.Tools["archive_fail"] || AreaStatus(s, fs) != "fail" {
				t.Fatalf("archived %q, live %q", m.value, AreaStatus(s, fs))
			}
			return
		}
	}
	t.Fatal("no hosts row")
}
