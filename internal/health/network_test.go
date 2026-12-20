package health

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/rules"
)

func netStep(id string) *probe.Step {
	return &probe.Step{ID: id, Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
}

func testEchoes() *EchoSeries {
	d := &EchoSeries{}
	for i := range echoRounds {
		d.Times = append(d.Times, time.Unix(100+int64(i), 0))
	}
	for i, id := range []string{"gateway", "ru", "world"} {
		p := &d.Peers[i]
		p.ID = id
		for range echoRounds {
			p.Points = append(p.Points, EchoPoint{State: "ok", US: int64(i+1) * 10000})
		}
	}
	return d
}

func TestEchoCorrelatesRoundsWithoutCountingUnknowns(t *testing.T) {
	d := testEchoes()
	for i := 1; i < 3; i++ {
		v := d.Peers[i].Points
		v[0] = EchoPoint{State: "timeout"}
		v[1] = EchoPoint{State: "early"}
		v[2].US += 30000
		v[3].US += 29999
	}
	d.Peers[1].Points[5] = EchoPoint{State: "unknown"}
	d.Peers[0].Points[6] = EchoPoint{State: "unreachable"}
	d.calculate()
	loss, ping := netStep("health_loss"), netStep("health_ping")
	d.lossStep(loss)
	d.pingStep(ping)
	p := d.Peers[1]
	if p.Sent != 10 || p.Replies != 9 || p.Missed != 1 || p.Unknown != 2 || p.Median != 20000 || p.Worst != 50000 || p.Spikes != 1 || !p.Points[2].Spike || p.Points[3].Spike {
		t.Fatalf("echo: %+v", p)
	}
	if loss.Status != "warn" || ping.Status != "warn" || loss.Facts["health.echo_both"] != "true" || loss.Facts["health.paired_misses"] != "1" || ping.Facts["health.ping_spikes"] != "2" || ping.Facts["health.paired_spikes"] != "1" {
		t.Fatalf("%v %v", loss.Facts, ping.Facts)
	}
	pts := d.trafficPoints()
	if len(pts) != 3 || !pts[0].At.Equal(d.Times[0]) || !pts[1].At.Equal(d.Times[2]) || !pts[2].At.Equal(d.Times[6]) {
		t.Fatal(pts)
	}
}

func TestEchoNoFalsePathDiagnosis(t *testing.T) {
	for _, state := range []string{"timeout", "unknown", "early", "ok"} {
		t.Run(state, func(t *testing.T) {
			d := testEchoes()
			for i := 1; i < 3; i++ {
				for j := range echoRounds {
					d.Peers[i].Points[j] = EchoPoint{State: state, US: 500}
				}
				if state == "ok" {
					d.Peers[i].Points[5].US = 90000
				}
			}
			d.calculate()
			l, p := netStep("health_loss"), netStep("health_ping")
			d.lossStep(l)
			d.pingStep(p)
			if p.Status != "warn" || l.Status != "warn" || l.Facts["health.echo_both"] == "true" || l.Facts["health.echo_mixed"] == "true" || p.Facts["health.ping_varied"] == "true" || d.SubMS != (state == "ok") {
				t.Fatal(l, p)
			}
			if state != "ok" && (p.Facts["health.world_median_ms"] != "" || len(d.trafficPoints()) > 0) {
				t.Fatal(p)
			}
			if state == "early" && d.Peers[2].Sent != 0 {
				t.Fatal("short Windows timeout counted as a packet loss")
			}
		})
	}
}

func TestMeasurePacketSizesAndExplicitRefusal(t *testing.T) {
	if !slices.Equal(packetSizes(0), []int{576, 1200, 1280, 1360, 1400, 1450, 1492, 1500}) || !slices.Equal(packetSizes(1280), []int{576, 1200, 1280}) || !slices.Equal(packetSizes(550), []int{550}) {
		t.Fatal(packetSizes(1280))
	}
	for _, test := range []struct {
		state, reason, status string
		largest               string
	}{
		{"ok", "false", "ok", "1450"},
		{"too_big", "true", "ok", "1400"},
		{"timeout", "false", "warn", "1400"},
		{"early", "false", "warn", "1400"},
		{"conflict", "false", "warn", "1450"},
		{"silent", "false", "warn", ""},
	} {
		t.Run(test.state, func(t *testing.T) {
			env := networkEnv{interval: time.Millisecond}
			env.echo = func(_ netip.Addr, n int, df bool, wait time.Duration) (time.Duration, string) {
				if n > 1450 || !df || wait != 1500*time.Millisecond {
					t.Errorf("n %d df %t wait %v", n, df, wait)
				}
				switch {
				case test.state == "silent":
					return 0, "timeout"
				case test.state == "conflict" && n == 1400:
					return 0, "too_big"
				case test.state != "conflict" && n > 1400:
					return 0, test.state
				default:
					return time.Millisecond, "ok"
				}
			}
			s := netStep("health_path_mtu")
			pathMTU(t.Context(), env, pathInfo{adapter: &probe.Adapter{MTU: 1450}, vpn: true}, s)
			f := s.Facts
			if s.Status != test.status || f["health.df_max"] != "1450" || f["health.df_vpn"] != "true" || f["health.df_rejected"] != test.reason || f["health.df_ru"] != test.largest || f["health.df_world"] != test.largest {
				t.Fatal(s.Status, f)
			}
		})
	}
}

func TestDNSAttemptOneQuestionAndMatchedResponse(t *testing.T) {
	for test, want := range map[string]string{"ok": "ok", "refused": "refused", "truncated": "truncated", "mismatch": "error", "empty": "empty", "server": "servfail", "other": "empty", "bad": "error", "malformed": "error", "uppercase": "ok"} {
		t.Run(test, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			deadline := time.Now().Add(2 * time.Second)
			client.SetDeadline(deadline)
			server.SetDeadline(deadline)
			done := make(chan error, 1)
			go func() {
				defer server.Close()
				var buf [512]byte
				n, err := server.Read(buf[:])
				if err != nil {
					done <- err
					return
				}
				var msg dnsmessage.Message
				if err = msg.Unpack(buf[:n]); err != nil || msg.ID != 19 || msg.Response || !msg.RecursionDesired || len(msg.Questions) != 1 || msg.Questions[0] != dnsQuestion {
					done <- errors.New("expected one A query")
					return
				}
				msg.Response = true
				name := dnsQuestion.Name
				switch test {
				case "mismatch":
					msg.ID++
				case "bad":
					msg.Questions[0].Type = dnsmessage.TypeAAAA
				case "other":
					name = dnsmessage.MustNewName("example.net.")
				case "uppercase":
					name = dnsmessage.MustNewName("EXAMPLE.com.")
					msg.Questions[0].Name = name
				case "truncated":
					msg.Truncated = true
				case "refused":
					msg.RCode = dnsmessage.RCodeRefused
				case "server":
					msg.RCode = dnsmessage.RCodeServerFailure
				}
				if test != "empty" {
					msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET}, Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 1}}}}
				}
				reply, err := msg.Pack()
				if err != nil {
					done <- err
					return
				}
				if test == "malformed" {
					reply = []byte{0}
				}
				_, err = server.Write(reply)
				done <- err
			}()
			got := queryOnce(client, 19)
			if err := <-done; err != nil || got != want {
				t.Fatalf("got %s want %s: %v", got, want, err)
			}
		})
	}
}

func TestDNSRepairRequiresEveryAddressAndWorkingDHCP(t *testing.T) {
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	const first, second, automatic = "192.0.2.53", "192.0.2.54", "192.0.2.1"
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"both silent", true}, {"absent", false}, {"one missing", false}, {"different interface", false},
		{"different name", false}, {"not manual", false}, {"normal reply", false}, {"other interface replied", false},
		{"five replies", false}, {"one reply", false}, {"refused", false}, {"unknown", false}, {"incomplete", false},
		{"over series limit", false}, {"series failed", false}, {"DHCP failed", false}, {"same DHCP", false}, {"check failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := dnsFix{Adapter: "Wired", Index: 17, Manual: []string{first, second}, DHCP: []string{automatic}}
			var servers []dnsServer
			for _, ip := range candidate.Manual {
				servers = append(servers, dnsServer{Adapter: candidate.Adapter, index: 17, Server: ip, Manual: true, Error: "timeout"})
			}
			series := netStep("health_dns_series")
			env := networkEnv{dns: func(_ context.Context, ip string) string {
				if ip == second {
					switch tc.name {
					case "five replies":
						return "ok"
					case "refused", "unknown":
						return tc.name
					}
				}
				return "timeout"
			}}
			dnsSeries(t.Context(), env, []probe.Adapter{{DNS: candidate.Manual}}, series)
			runs := series.Evidence["resolvers"].([]DNSRun)
			s := netStep("health_dns")
			switch tc.name {
			case "absent":
				servers = []dnsServer{{Server: automatic, Adapter: candidate.Adapter, index: 17, Ms: 2}}
			case "one missing":
				servers = servers[:1]
			case "different interface":
				servers[1].index++
			case "different name":
				servers[1].Adapter = "other"
			case "not manual":
				servers[1].Manual = false
			case "normal reply":
				servers[1].Error = ""
				servers[1].Ms = 3
			case "other interface replied":
				servers = append(servers, dnsServer{Server: second, Adapter: "other", index: 3, Ms: 3})
			case "one reply":
				runs[1].Attempts[0].State = "ok"
				runs[1].Timeouts--
				runs[1].Replies++
			case "incomplete":
				runs[1].Attempts = runs[1].Attempts[:dnsRounds-1]
				runs[1].Timeouts--
			case "over series limit":
				runs = runs[:1]
			case "series failed":
				runs = nil
			case "same DHCP":
				candidate.DHCP = []string{first}
			case "check failed":
				s.Status = "error"
			}
			series.Evidence["resolvers"] = runs
			finishDNS(s, servers, []dnsFix{candidate}, runs, func(ip string) bool { return tc.name != "DHCP failed" && (ip == automatic || tc.name == "same DHCP") })
			res := &Result{Steps: []probe.Step{*s, *series}}
			var fixes []string
			for _, f := range rules.MatchAll(rs, res.Facts()) {
				if f.Fix != "" {
					fixes = append(fixes, f.Fix)
				}
				if tc.name == "five replies" && f.ID == "health_dns_dead" {
					t.Fatal("contradictory samples reported as definitely dead")
				}
			}
			if tc.name == "five replies" && (s.Facts["health.dns_conflict"] != "true" || s.Status != "warn") {
				t.Error(s)
			}
			if (s.Evidence["dns_fix"] != nil) != tc.want || slices.Contains(fixes, "dns_auto") != tc.want {
				t.Fatal(s, fixes)
			}
			// Even a stale requested fix ID must not create an unsupported action.
			plan := MakePlan(res, []string{"dns_auto"})
			i := slices.IndexFunc(plan.Actions, func(a Action) bool { return a.ID == "dns_source" })
			if (i >= 0) != tc.want {
				t.Fatal(plan)
			}
			if i >= 0 && (plan.Actions[i].Value != "dhcp" || plan.Actions[i].Index != 17 || plan.Undo[i] == nil || plan.Undo[i].Value != "static" || !slices.Equal(plan.Undo[i].Values, candidate.Manual)) {
				t.Fatal(plan)
			}
		})
	}
}

func TestLinkLocalDNSKeepsInterfaceInQueries(t *testing.T) {
	ads := []probe.Adapter{{DNS: []string{"fe80::1%12", "fe80::1%12", "2001:db8::1"}}, {DNS: []string{"fe80::1%14", "2001:db8::1"}}}
	env := networkEnv{dns: func(_ context.Context, server string) string {
		if !slices.Contains([]string{"fe80::1%12", "fe80::1%14", "2001:db8::1"}, server) {
			t.Error("wrong target", server)
		}
		return "ok"
	}}
	s := netStep("health_dns_series")
	dnsSeries(t.Context(), env, ads, s)
	if s.Facts["health.dns_series_servers"] != "3" || s.Facts["health.dns_series_ok"] != "15" {
		t.Fatal(s)
	}
}

func TestAdapterErrorsExcludeReset(t *testing.T) {
	for _, tc := range []struct {
		start, end             uint64
		status, delta, growing string
	}{
		{7, 0, "warn", "", ""}, {7, 7, "ok", "0", "false"}, {7, 16, "ok", "9", "false"}, {7, 17, "ok", "10", "true"},
	} {
		s := netStep("health_adapter")
		adapterErrors(s, tc.start, tc.end)
		if s.Status != tc.status || s.Facts["health.errors_new"] != tc.delta || s.Facts["health.errors_growing"] != tc.growing || s.Evidence["errors_total"] != tc.end {
			t.Errorf("%d -> %d: %v", tc.start, tc.end, s)
		}
	}
}

func TestDNSRoundsBoundedPerDistinctServer(t *testing.T) {
	var calls sync.Map
	env := networkEnv{interval: time.Millisecond, dns: func(ctx context.Context, server string) string {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing deadline")
		}
		v, _ := calls.LoadOrStore(server, new(atomic.Int32))
		i := v.(*atomic.Int32).Add(1)
		switch server {
		case "192.0.2.1":
			if i == 3 {
				return "timeout"
			}
		case "192.0.2.2":
			return "refused"
		case "192.0.2.3":
			if i == 1 {
				return "unknown"
			}
		case "192.0.2.4":
		default:
			t.Error("unexpected DNS server", server)
		}
		return "ok"
	}}
	ads := []probe.Adapter{{DNS: []string{"invalid", "0.0.0.0", "fec0::1", "224.0.0.1", "192.0.2.1", "::ffff:192.0.2.1", "192.0.2.2"}}, {DNS: []string{"192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5"}}}
	s := netStep("health_dns_series")
	dnsSeries(t.Context(), env, ads, s)
	f := s.Facts
	if s.Status != "warn" || f["health.dns_series_servers"] != "5" || f["health.dns_series_requests"] != "20" || f["health.dns_series_ok"] != "13" || f["health.dns_series_timeouts"] != "1" || f["health.dns_series_mixed"] != "1" || f["health.dns_series_silent"] != "1" || f["health.dns_intermittent"] != "true" {
		t.Fatal(s.Status, f)
	}
	data, err := json.Marshal(s)
	if err != nil || strings.Contains(string(data), "192.0.2.") {
		t.Fatal("exposed configured resolver", err)
	}
	s = netStep("health_dns_series")
	dnsSeries(t.Context(), env, nil, s)
	if s.Status != "skip" || s.Facts["health.dns_intermittent"] != "" {
		t.Fatal(s)
	}
}

func TestIPFamilyComparisonControls(t *testing.T) {
	for _, test := range []struct {
		name                  string
		v4, v6                int
		fact, partial, v4fail string
	}{
		{"no-v6", 3, -1, "none", "false", "false"},
		{"no-v4", -1, 3, "ok", "false", "false"},
		{"none", -1, -1, "none", "false", "false"},
		{"v6-down", 2, 0, "broken", "true", "false"},
		{"v6-mixed", 3, 1, "ok", "true", "false"},
		{"v4-down", 0, 3, "ok", "false", "true"},
		{"both-down", 0, 0, "", "false", "false"},
		{"weak-v4", 1, 0, "", "true", "false"},
		{"cancelled-v6", 3, -2, "", "false", "false"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls4, calls6 atomic.Int32
			ad := probe.Adapter{IPv6Global: test.v6 != -1, IPv4: []string{"169.254.1.1", "127.0.0.1"}}
			if test.v4 >= 0 {
				ad.IPv4 = append(ad.IPv4, "192.168.10.2")
			}
			env := networkEnv{connect: func(_ context.Context, network, host string) string {
				ip := netip.MustParseAddr(host)
				switch {
				case network == "tcp4" && ip.Is4():
					if int(calls4.Add(1)) <= test.v4 {
						return "ok"
					}
				case network == "tcp6" && ip.Is6():
					if int(calls6.Add(1)) <= test.v6 {
						return "ok"
					}
					if test.v6 == -2 {
						return "unknown"
					}
				default:
					t.Error("mismatched pair", network, host)
				}
				return "timeout"
			}}
			v := compareFamilies(t.Context(), env, []probe.Adapter{ad})
			s6, s := netStep("health_ipv6"), netStep("health_families")
			v.ipv6Step(s6, nil)
			v.step(s, nil)
			if s6.Facts["health.ipv6"] != test.fact || s.Facts["health.tcp_partial"] != test.partial || s.Facts["health.tcp4_only_failed"] != test.v4fail || len(v.Rows) != 3 {
				t.Fatal(v, s6, s)
			}
			if (test.v4 == -1) != (calls4.Load() == 0) || (test.v6 == -1) != (calls6.Load() == 0) {
				t.Fatal(calls4.Load(), calls6.Load())
			}
			if (test.v4 < 0) != (s.Facts["health.tcp4_ok"] == "") || (test.v6 == -1) != (s.Facts["health.tcp6_ok"] == "") {
				t.Fatal(s.Facts)
			}
		})
	}
}

func TestPathFallbackDoesNotPretendToKnowTheRoute(t *testing.T) {
	c := checker{ctx: t.Context(), adapters: []probe.Adapter{
		{Index: 1, Name: "First"}, {Index: 2, Name: "Wired", MTU: 1500, Gateways: []string{"192.0.2.1"}},
	}}
	for _, mode := range []string{"error", "panic", "absent", "direct"} {
		env := networkEnv{route: func(netip.Addr) (uint32, error) {
			switch mode {
			case "error":
				return 1, errors.New("route unavailable")
			case "panic":
				panic("provider")
			case "direct":
				return 1, nil
			}
			return 99, nil
		}, mtu: func(uint64) (uint32, bool) { return 1400, true }}
		p := c.path(env)
		if p.adapter == nil || p.fallback != (mode != "direct") || p.router.IsValid() != p.fallback || p.adapter.MTU != 1400 || c.adapters[1].MTU != 1500 {
			t.Errorf("%s: %+v", mode, p)
		}
	}
}

func TestNetworkMeasurementsReuseSeriesAndRunIndependently(t *testing.T) {
	if len(Areas) != 18 || len(NetworkAreas) != 8 || !slices.Equal(Areas[10:], NetworkAreas) {
		t.Fatal(Areas)
	}
	c := checker{ctx: t.Context(), adapters: []probe.Adapter{
		{Index: 1, LUID: 1, GUID: "first", Kind: "wifi", Name: "Wi-Fi", Mbps: 100, MTU: 1500, IPv4: []string{"192.168.10.2"}, Gateways: []string{"192.168.10.1"}},
		{Index: 2, LUID: 2, GUID: "second", Kind: "cable", Name: "Ethernet", Mbps: 1000, IPv4: []string{"192.168.12.2"}, IPv6Global: true, Gateways: []string{"fe80::a", "192.168.12.1"}, DNS: []string{"192.168.12.1"}, MTU: 1500},
	}}
	var echoes, large, tcp, dns, nic, route atomic.Int32
	env := networkEnv{
		interval: time.Millisecond, counterInterval: 25 * time.Millisecond,
		route: func(netip.Addr) (uint32, error) { route.Add(1); return 2, nil },
		mtu: func(luid uint64) (uint32, bool) {
			if luid != 2 {
				t.Error("wrong MTU interface", luid)
			}
			return 1400, true
		},
		echo: func(ip netip.Addr, n int, df bool, wait time.Duration) (time.Duration, string) {
			if ip.IsPrivate() && ip.String() != "192.168.12.1" {
				t.Error("wrong gateway", ip)
			}
			if df {
				large.Add(1)
			} else if n == 60 {
				echoes.Add(1)
			}
			return 12 * time.Millisecond, "ok"
		},
		connect: func(context.Context, string, string) string { tcp.Add(1); return "ok" },
		dns:     func(context.Context, string) string { dns.Add(1); return "ok" },
		counts: func(luid uint64) (octets, bool) {
			if luid != 2 {
				t.Error("wrong adapter", luid)
			}
			i := nic.Add(1)
			return octets{down: uint64(i) * 80000, receiveSpeed: 1_000_000}, true
		},
		journal: func(context.Context) *inspect.Journal {
			return &inspect.Journal{Hours: 24, Coverage: map[string]string{"dns": "ok"}}
		},
		cdn: func(context.Context) []inspect.CDNSample {
			return []inspect.CDNSample{{Host: "example.com", Kind: "cover", Attempts: []inspect.Attempt{{Stage: "ok", Status: 206}}}}
		},
	}
	meter := &fakeBackground{state: "declined"}
	c.active = c.path(env)
	checks := c.networkChecks(env, meter)
	link, mtu := netStep("health_adapter"), netStep("health_mtu")
	c.adapter(link)
	c.mtu(mtu)
	res := &Result{Steps: []probe.Step{*link, *mtu}, adapters: c.physical()}
	ref := c.captureReference(res, nil)
	if link.Facts["health.link_mbps"] != "1000" || mtu.Facts["health.mtu_adapter"] != "Ethernet" || mtu.Facts["health.mtu"] != "1400" || !slices.Equal(ref.Fields["adapter"].Items, []string{stamp("second")}) {
		t.Errorf("settings and baseline must use the route's adapter: %v %v %v", link.Facts, mtu.Facts, ref.Fields["adapter"])
	}
	if len(checks) != 9 {
		t.Fatal("missing measurements")
	}
	var wg sync.WaitGroup
	for id, check := range checks {
		wg.Go(func() {
			s := netStep(id)
			check(s)
			if id == "health_traffic" {
				if s.Status != "warn" || s.Facts["health.app_meter"] != "declined" || s.Facts["health.link_busy"] != "true" || s.Facts["health.peak_down_kbps"] == "" {
					t.Error(s)
				}
			} else if s.Status != "ok" || len(s.Facts) == 0 {
				t.Error(s)
			}
		})
	}
	wg.Wait()
	if meter.closed.Load() != 1 || echoes.Load() != 36 || large.Load() != 10 || tcp.Load() != 6 || dns.Load() != 5 || nic.Load() != 9 || route.Load() != 1 {
		t.Fatal(meter.closed.Load(), echoes.Load(), large.Load(), tcp.Load(), dns.Load(), nic.Load(), route.Load())
	}
}

func TestCounterResetsRatesAndUnknownLink(t *testing.T) {
	start := time.Now()
	a, b := octets{100, 100, 10000, math.MaxUint64}, octets{2100, 1430, 10000, math.MaxUint64}
	s, ok := intervalRate(a, b, start, start.Add(2*time.Second))
	if !ok || s.Down != 1000 || s.Up != 665 || s.DownLink != 10000 || s.UpLink != 0 || s.Millis != 2000 {
		t.Fatal(s)
	}
	var d LinkActivity
	d.add(s)
	if d.Busy != 1 {
		t.Fatal(d)
	}
	b.receiveSpeed = 9000
	changed, _ := intervalRate(a, b, start, start.Add(time.Second))
	d.add(changed)
	if d.Busy != 1 || changed.DownLink != 0 || d.PeakDown != 2000 || d.PeakUp != 1330 {
		t.Fatal(d)
	}
	if _, ok = intervalRate(b, a, start, start.Add(time.Second)); ok {
		t.Fatal("counter reset treated as a transfer")
	}
	if _, ok = intervalRate(a, b, start, start); ok {
		t.Fatal("zero length interval")
	}
}

type fakeBackground struct {
	closed atomic.Int32
	state  string
	signal chan struct{}
}

func (m *fakeBackground) Close() error {
	if m.closed.Add(1) == 1 && m.signal != nil {
		close(m.signal)
	}
	return nil
}
func (m *fakeBackground) Summary(time.Time, time.Time, []live.TrafficPoint) *live.TrafficSummary {
	return &live.TrafficSummary{State: m.state}
}

func TestLateOptionalMeterStoppedOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	delay := make(chan struct{})
	m := &fakeBackground{signal: make(chan struct{})}
	result := startMeter(ctx, func() backgroundMeter {
		cancel()
		<-delay
		return m
	})
	close(delay)
	if _, ok := result.(missingMeter); !ok {
		t.Fatalf("%T", result)
	}
	select {
	case <-m.signal:
	case <-time.After(time.Second):
		t.Fatal("late meter was left open")
	}
	if m.closed.Load() != 1 {
		t.Fatal(m.closed.Load())
	}
	fromPanic := startMeter(t.Context(), func() backgroundMeter { panic("unavailable") })
	if got := fromPanic.Summary(time.Now(), time.Now(), nil); got.State != "failed" {
		t.Fatal(got)
	}
}

func TestNetworkStepDeadlineAndPanicAreLocal(t *testing.T) {
	s := netStep("health_events")
	networkStep(t.Context(), time.Second, func(_ context.Context, _ *probe.Step) { panic("private") })(s)
	if s.Status != "error" || len(s.Evidence) > 0 {
		t.Fatal(s)
	}
	gate, started, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	networkStep(ctx, time.Second, func(ctx context.Context, s *probe.Step) {
		close(started)
		<-gate
		s.Facts["late"] = "update"
		close(finish)
	})(s)
	close(gate)
	select {
	case <-finish:
	case <-time.After(2 * time.Second):
		t.Fatal("worker didn't return")
	}
	if s.Status != "skip" || s.Facts["late"] != "" {
		t.Fatal(s)
	}
	networkStep(t.Context(), 10*time.Millisecond, func(ctx context.Context, s *probe.Step) {
		<-ctx.Done()
		s.Facts["deadline"] = "late"
	})(s)
	if s.Status != "error" || len(s.Facts) != 0 {
		t.Fatal(s)
	}
}

func TestHistoryCoverageAndCounts(t *testing.T) {
	journal := &inspect.Journal{Hours: 24, Coverage: map[string]string{"dns": "ok", "wifi": "denied"}, Entries: []inspect.JournalEntry{
		{Source: "wifi", Kind: "wifi_off", AfterWake: true}, {Source: "wifi", Kind: "wifi_on"},
		{Source: "dns", Kind: "dns_timeout"}, {Source: "dns", Kind: "dns_timeout"},
		{Source: "network", Kind: "disconnected"}, {Source: "dhcp", Kind: "renew_failed"},
	}}
	s := netStep("health_events")
	journalStep(journal, s)
	if s.Status != "warn" || s.Facts["health.journal_sources"] != "1" || s.Facts["health.journal_repeated"] != "false" || s.Facts["health.journal_disconnects"] != "2" || s.Facts["health.journal_after_wake"] != "1" {
		t.Fatal(s)
	}
	journal.Coverage["wifi"] = "ok"
	journal.Entries = append(journal.Entries, inspect.JournalEntry{Kind: "wifi_failed"})
	for _, e := range []inspect.JournalEntry{{Kind: "reset"}, {Kind: "start_error"}, {Source: "dhcp", Kind: "lease_denied"}, {Kind: "dns_timeout"}, {Kind: "wifi_failed"}} {
		x := *journal
		x.Entries = append(slices.Clone(x.Entries), e)
		s := netStep("health_events")
		journalStep(&x, s)
		if s.Status != "ok" || s.Facts["health.journal_repeated"] != "true" {
			t.Fatal(s)
		}
	}
}

func TestCDNCountsSuccessOnlyAfterConfirmedContent(t *testing.T) {
	sample := func(kind string, stages ...string) inspect.CDNSample {
		v := inspect.CDNSample{Kind: kind}
		for _, stage := range stages {
			code := map[string]int{"ok": 206, "content": 200, "http": 403, "body": 200}[stage]
			v.Attempts = append(v.Attempts, inspect.Attempt{Status: code, Stage: stage})
		}
		return v
	}
	ok := sample("cover", "ok")
	failed := sample("icon", "tcp", "tls")
	s := netStep("health_cdn")
	cdnStep([]inspect.CDNSample{ok, sample("script", "dns", "ok"), failed, sample("script", "standin"), sample("cover", "content")}, s)
	for key, want := range map[string]string{"ok": "2", "retried": "1", "failed": "1", "partial": "true", "all_failed": "false", "response": "1", "unavailable": "1", "steam": "1", "scripts": "1", "standins": "1"} {
		if s.Facts["health.cdn_"+key] != want {
			t.Errorf("%s: %v", key, s.Facts)
		}
	}
	if s.Status != "warn" {
		t.Fatal(s.Status)
	}
	for _, stage := range []string{"unknown", "standin", "unavailable", "content", "http", "body", "tcp"} {
		s := netStep("health_cdn")
		cdnStep([]inspect.CDNSample{ok, sample("script", stage)}, s)
		if s.Status != "warn" || s.Facts["health.cdn_partial"] != "false" || s.Facts["health.cdn_failed"] != "0" {
			t.Fatal(s)
		}
	}
	s = netStep("health_cdn")
	cdnStep([]inspect.CDNSample{failed, sample("script", "dns", "dns")}, s)
	if s.Facts["health.cdn_all_failed"] != "true" || s.Facts["health.cdn_partial"] != "false" {
		t.Fatal(s)
	}
}

func TestSubMillisecondExternalEchoKeepsGateway(t *testing.T) {
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	d := testEchoes()
	for i := range d.Peers {
		for j := range d.Peers[i].Points {
			d.Peers[i].Points[j].US = 500
		}
		d.Peers[i].Points[7] = EchoPoint{US: 95000, State: "ok"}
		d.Peers[i].Points[8] = EchoPoint{State: "timeout"}
	}
	// External spikes also occur outside the gateway's two bad rounds.
	d.Peers[1].Points[10].US = 160000
	d.calculate()
	l, p := netStep("health_loss"), netStep("health_ping")
	d.lossStep(l)
	d.pingStep(p)
	f := (&Result{Steps: []probe.Step{*l, *p}}).Facts()
	if f["health.ping_spikes"] != "1" || f["health.echo_both"] != "false" || len(d.trafficPoints()) != 2 || d.Peers[1].Spikes != 2 {
		t.Fatalf("gateway and external results mixed: %v", f)
	}
	var ids []string
	for _, find := range rules.MatchAll(rs, f) {
		ids = append(ids, find.ID)
	}
	if !slices.Contains(ids, "health_echo_local") || !slices.Contains(ids, "health_ping_varied") || !slices.Contains(ids, "health_loss_single") || slices.Contains(ids, "health_loss_pair") {
		t.Fatal(ids)
	}
}
