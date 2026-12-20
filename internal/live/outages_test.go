package live

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"whynet/internal/probe"
)

func TestMonitorChecksDNSOnFirstPairedLoss(t *testing.T) {
	p := monitorProbe{env: Env{Echo: func(netip.Addr, int, time.Duration) (Reply, bool, error) { return Reply{}, false, nil }}, dns: func() string { return "ok" }}
	x, _ := p.pulse(t.Context(), 2, false)
	if x.DNS != "ok" || x.RU != "miss" || x.World != "miss" {
		t.Fatal(x)
	}
	if x, _ = p.pulse(t.Context(), 3, false); x.DNS != "" {
		t.Fatal("extra lookup on each failed ping", x)
	}
}

func TestMonitorStuckResolver(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	p := monitorProbe{env: Env{Echo: func(netip.Addr, int, time.Duration) (Reply, bool, error) {
		return Reply{Kind: "reply", RTT: 5 * time.Millisecond}, true, nil
	}}, dns: func() string { <-block; return "ok" }}
	x, _ := p.pulse(t.Context(), 0, true)
	if x.DNS != "miss" {
		t.Fatal(x)
	}
	var m monitorTracker
	m.observe(x, false)
	x, _ = p.pulse(t.Context(), 1, true)
	if x.DNS != "unknown" {
		t.Fatal("blocked resolver was called twice", x)
	}
	m.observe(x, false)
	x.Seconds, x.DNS = 2, "ok"
	m.observe(x, false)
	if len(m.Incidents) != 1 || m.Incidents[0].Restored == nil || *m.Incidents[0].Restored != 2 || m.DNS.Misses != 1 || m.DNS.Unknown != 1 {
		t.Fatal(m)
	}
}

func TestMonitorLongRunsAndCap(t *testing.T) {
	for _, n := range []int{15, 60, 180} {
		if !ValidMonitorMinutes(n) {
			t.Fatal(n)
		}
		m := monitorTracker{}
		for i := range n * 60 {
			x := MonitorTick{Seconds: i, RU: "ok", World: "ok", Router: "ok", DNS: "ok"}
			if i%60 == 10 {
				x.DNS = "miss"
			}
			m.observe(x, false)
		}
		m.intervals()
		if m.Period != 60 || m.Repeated != n || m.Samples != n*60 || m.PeriodKind != "dns" {
			t.Fatal(m.Period, m.Repeated, m.Samples)
		}
	}
	m := monitorTracker{}
	for i := range 10800 {
		x := MonitorTick{Seconds: i, RU: "ok", World: "ok", Router: "ok"}
		if i%2 == 0 {
			x.World, x.RU = "miss", "miss"
		}
		m.observe(x, false)
	}
	m.intervals()
	if !m.Truncated || len(m.Incidents) != 512 || m.World.Misses != 5400 || m.Period != 0 {
		t.Fatal("unbounded incidents or bad totals")
	}
}

func TestMonitorIntervals(t *testing.T) {
	var m monitorTracker
	for s := 0; s < 130; s++ {
		x := MonitorTick{Seconds: s, Router: "ok", RU: "ok", World: "ok", DNS: "ok"}
		if s%40 == 10 || s%40 == 11 {
			x.RU, x.World = "miss", "miss"
		}
		if s == 18 {
			x.World = "miss"
		} // one control is insufficient
		m.observe(x, false)
	}
	m.intervals()
	if len(m.Incidents) != 3 || m.Repeated != 3 || m.Period != 40 || m.Facts()["watch.repeated"] != "true" {
		t.Fatalf("period %+v", m)
	}
	i := m.Incidents[1]
	if i.Start != 50 || i.Restored == nil || *i.Restored != 52 || i.Router.Replies != 2 || i.DNS.Replies != 2 || i.RU.Misses != 2 {
		t.Fatalf("episode %+v", i)
	}
}
func TestMonitorGapAndRecovery(t *testing.T) {
	var m monitorTracker
	for _, s := range []int{0, 1, 2, 45, 46, 47, 48, 49, 50, 51, 52} {
		x := MonitorTick{Seconds: s, RU: "ok", World: "ok", Router: "ok"}
		if s == 1 || s == 2 {
			x.Router, x.RU, x.World = "miss", "miss", "miss"
		}
		if s == 45 {
			x.DNS = "miss"
		}
		if s == 48 {
			x.DNS = "ok"
		}
		m.observe(x, false)
	}
	f := m.Facts()
	if m.Gaps != 1 || f["watch.partial"] != "true" || f["watch.gateway"] != "true" || f["watch.dns"] != "true" || len(m.Incidents) != 2 {
		t.Fatal(m, f)
	}
	if m.Incidents[0].Restored != nil || m.Incidents[1].Restored == nil || *m.Incidents[1].Restored != 48 {
		t.Fatal("gap treated as recovery")
	}
	var silent monitorTracker
	for i := range 18 {
		silent.observe(MonitorTick{Seconds: i, RU: "miss", World: "miss", Router: "miss", DNS: "unknown"}, false)
	}
	if s := silent.Facts(); s["watch.gateway"] != "" || s["watch.partial"] != "true" {
		t.Fatal("silent router blamed")
	}
}
func TestMonitorStopsAndUnavailable(t *testing.T) {
	p := monitorProbe{env: Env{Echo: func(netip.Addr, int, time.Duration) (Reply, bool, error) { panic("echo unavailable") }}, dns: func() string { panic("DNS unavailable") }}
	v, _ := p.pulse(t.Context(), 42, true)
	if v.RU != "unknown" || v.World != "unknown" || v.DNS != "unknown" || v.Router != "" {
		t.Fatal(v)
	}
	env := testEnv(fakeNet{}, []probe.Adapter{{Index: 1, Gateways: []string{"192.168.1.1"}}}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if Monitor(ctx, env, 15, nil, nil) != nil || Monitor(t.Context(), env, 2, nil, nil) != nil {
		t.Fatal("cancellation or invalid duration")
	}
}

func TestMonitorEarlyTimeoutPairIsNotAnOutage(t *testing.T) {
	for _, tc := range []struct {
		elapsed  time.Duration
		state    string
		episodes int
	}{
		{9 * time.Millisecond, "unknown", 0}, {47 * time.Millisecond, "unknown", 0}, {650 * time.Millisecond, "miss", 1},
	} {
		p := monitorProbe{env: Env{Echo: func(_ netip.Addr, _ int, wait time.Duration) (Reply, bool, error) {
			return echoReply(Reply{}, ipReqTimedOut, tc.elapsed, wait)
		}}, dns: func() string { return "ok" }}
		m := monitorTracker{}
		for i := range 10 {
			m.observe(MonitorTick{Seconds: i, RU: "ok", World: "ok", DNS: "ok"}, false)
		}
		tick, local := p.pulse(t.Context(), 10, false)
		m.observe(tick, local)
		f := m.Facts()
		if tick.RU != tc.state || tick.World != tc.state || len(m.Incidents) != tc.episodes || (f["watch.partial"] == "true") != (tc.episodes == 0) || (f["watch.external"] == "true") != (tc.episodes == 1) {
			t.Errorf("elapsed %v: tick=%v facts=%v incidents=%v", tc.elapsed, tick, f, m.Incidents)
		}
	}
}
