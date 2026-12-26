package live

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"whynet/internal/probe"
)

var (
	ipRouter = netip.MustParseAddr("192.168.1.1")
	ipISP    = netip.MustParseAddr("100.64.0.1")
	ipCore   = netip.MustParseAddr("10.1.1.1")
	ipServer = netip.MustParseAddr("185.25.182.77")
)

// fakeNet is a route of four nodes: router, ISP edge, core, then whatever is pinged. Nodes in
// silent answer neither pings nor TTL probes (a game server that ignores ICMP).
type fakeNet struct {
	silent map[netip.Addr]bool
	panics map[netip.Addr]bool
}

func (f fakeNet) echo(ip netip.Addr, ttl int, _ time.Duration) (Reply, bool, error) {
	if f.panics[ip] {
		panic("echo broke")
	}
	route := []netip.Addr{ipRouter, ipISP, ipCore}
	if ttl > 0 && ttl <= len(route) && ip != route[ttl-1] {
		return Reply{From: route[ttl-1], RTT: time.Duration(ttl) * time.Millisecond, Kind: "ttl"}, true, nil
	}
	if f.silent[ip] {
		return Reply{}, false, nil
	}
	return Reply{From: ip, RTT: 5 * time.Millisecond, Kind: "reply"}, true, nil
}

func testEnv(f fakeNet, ads []probe.Adapter, best uint32) Env {
	return Env{
		Echo: f.echo,
		WiFi: func(string) (WiFi, bool, error) {
			return WiFi{Signal: 54, Channel: 6, Band: "2.4", SSID: "HomeNet"}, true, nil
		},
		Adapters: func() ([]probe.Adapter, error) { return ads, nil },
		RouteIf:  func(netip.Addr) (uint32, error) { return best, nil },
		Resolve: func(_ context.Context, in string) (probe.Server, error) {
			return probe.Server{IP: netip.MustParseAddr(in)}, nil
		},
		ASN: func(_ context.Context, ip string) (string, string) { return "AS1", "TEST-NET" },
		Local: func(context.Context) probe.Local {
			return probe.Local{Facts: map[string]string{"local.vpn": "false"}, Evidence: map[string]any{"os": "test"}, Mask: map[string]string{}}
		},
		Markers: probe.Markers{VPNAdapters: []string{"warp"}},
		Tick:    2 * time.Millisecond, Timeout: 4 * time.Millisecond,
		TraceEvery: 5, WiFiEvery: 5, StandInAfter: 10, MaxTicks: 100000,
	}
}

var wifiAdapter = []probe.Adapter{{Name: "Wi-Fi", Kind: "wifi", Gateways: []string{"fe80::1", "192.168.1.1"}, Index: 5, GUID: "{G}"}}

func waitTicks(s *Session, n int) {
	for {
		s.mu.Lock()
		got := len(s.samples[0])
		s.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// A server that ignores pings gets its stand-in: the last node of its route that answers.
func TestSessionStandIn(t *testing.T) {
	var mu sync.Mutex
	updates := 0
	s, err := Start(context.Background(), testEnv(fakeNet{silent: map[netip.Addr]bool{ipServer: true}}, wifiAdapter, 5), ipServer.String(),
		func(p Progress) { mu.Lock(); updates++; mu.Unlock() })
	if err != nil {
		t.Fatal(err)
	}
	waitTicks(s, 30)
	s.Mark()
	waitTicks(s, 60)
	res := s.Finish(context.Background())

	if res.Facts["live.server_stand_in"] != ipCore.String() || res.Facts["live.server"] != "stable" {
		t.Errorf("stand-in: facts %v", res.Facts)
	}
	if res.Facts["live.router_kind"] != "wifi" || res.Facts["live.router"] != "stable" || res.Facts["local.vpn"] != "false" {
		t.Errorf("router: facts %v", res.Facts)
	}
	if b := stats(res, Beyond); b.Addr != ipISP || b.Kind != "isp" {
		t.Errorf("beyond: %+v", b.Link)
	}
	if len(res.Trace) < 3 || res.Trace[0].Addr != ipRouter.String() || res.Trace[2].Network != "TEST-NET" {
		t.Errorf("trace: %+v", res.Trace)
	}
	if res.WiFi == nil || res.WiFi.AvgSignal != 54 || res.Mask["HomeNet"] != "" || res.WiFi.Last.SSID != "HomeNet" {
		t.Errorf("wifi: %+v mask %v", res.WiFi, res.Mask)
	}
	if len(res.Lags) != 1 || res.Local["os"] != "test" || res.Errors != nil {
		t.Errorf("lags %v local %v errors %v", res.Lags, res.Local, res.Errors)
	}
	mu.Lock()
	defer mu.Unlock()
	if updates == 0 {
		t.Error("no progress sent")
	}
}

func TestSessionStopsByItself(t *testing.T) {
	env := testEnv(fakeNet{}, wifiAdapter, 5)
	env.MaxTicks = 20
	s, err := Start(context.Background(), env, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop after MaxTicks")
	}
	res := s.Finish(context.Background())
	if n := len(res.Chart.Series[Router].Ms); n != 20 || res.Facts["live.server"] != "none" {
		t.Errorf("%d points, facts %v", n, res.Facts)
	}
}

// A ping that panics leaves a missing measurement and an error. The session goes on.
func TestSessionPanicContained(t *testing.T) {
	s, err := Start(context.Background(), testEnv(fakeNet{panics: map[netip.Addr]bool{Controls[CtlWorld]: true}}, wifiAdapter, 5), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitTicks(s, 20)
	res := s.Finish(context.Background())
	if !strings.Contains(res.Errors["ping"], "echo broke") || stats(res, CtlWorld).State != "unmeasured" || res.Facts["live.router"] != "stable" {
		t.Errorf("errors %v facts %v", res.Errors, res.Facts)
	}
}

// A VPN client on this PC: the router is still the physical adapter's gateway; the path beyond is the VPN's.
func TestSessionVPNOnPC(t *testing.T) {
	ads := []probe.Adapter{
		{Name: "CloudflareWARP", Kind: "other", Gateways: []string{"172.16.0.1"}, Index: 9},
		{Name: "Ethernet", Kind: "cable", Gateways: []string{"192.168.1.1"}, Index: 5},
	}
	s, err := Start(context.Background(), testEnv(fakeNet{}, ads, 9), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitTicks(s, 10)
	res := s.Finish(context.Background())
	if r := stats(res, Router); r.Addr != ipRouter || r.Kind != "cable" || res.Facts["live.path_vpn"] != "true" || stats(res, Beyond).Kind != "vpn" {
		t.Errorf("router %+v facts %v beyond %+v", r.Link, res.Facts, stats(res, Beyond).Link)
	}
}

func TestSessionNoRouterAndCancel(t *testing.T) {
	if _, err := Start(context.Background(), testEnv(fakeNet{}, nil, 0), "", nil); !errors.Is(err, ErrNoRouter) {
		t.Errorf("no adapters: %v", err)
	}
	s, err := Start(context.Background(), testEnv(fakeNet{}, wifiAdapter, 5), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitTicks(s, 5)
	s.Cancel()
	s.Cancel() // twice is fine
}

// A frame stream whose stop gives an error broke off: the error is kept and the analysis told; a clean
// stop leaves both alone.
func TestSessionBrokenFrames(t *testing.T) {
	for _, broken := range []bool{true, false} {
		env := testEnv(fakeNet{}, wifiAdapter, 5)
		var onFrame func(uint32, time.Time)
		stopped := 0
		env.Foreground = func() string { return "game.exe" }
		env.ExeName = func(uint32) string { return "game.exe" }
		env.Frames = func(f func(uint32, time.Time)) (func() error, error) {
			onFrame = f
			return func() error {
				stopped++
				if broken {
					return errors.New("EOF")
				}
				return nil
			}, nil
		}
		s, err := Start(context.Background(), env, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		waitTicks(s, 20)
		// Pin the frame to the sample clock. A busy scheduler can skip ticks and push time.Now() past the recording.
		onFrame(1, s.started.Add(19*env.Tick))
		waitTicks(s, 40) // the recording goes on after the last frame: an end within the last tick is no break
		res := s.Finish(context.Background())
		if stopped != 1 {
			t.Errorf("broken %v: the stream was stopped %d times", broken, stopped)
		}
		if got := strings.Contains(res.Errors["frames"], "broke off: EOF"); got != broken {
			t.Errorf("broken %v: errors %v", broken, res.Errors)
		}
		want := map[bool]string{true: "failed", false: "no_game"}[broken] // no game in front for 30 s either way
		if res.Facts["live.frames"] != want {
			t.Errorf("broken %v: live.frames = %q, want %q", broken, res.Facts["live.frames"], want)
		}
	}
}

// The live fps goes away when no frame of any program came for a few seconds.
func TestUpdateDropsStaleFPS(t *testing.T) {
	for _, c := range []struct {
		last time.Duration
		want bool
	}{{9 * time.Second, true}, {2 * time.Second, false}} {
		var got Progress
		s := &Session{env: Env{Tick: 500 * time.Millisecond, Timeout: time.Second}, started: time.Now().Add(-10 * time.Second), lastFrame: c.last,
			runFrames: map[string]*runFrames{"game.exe": {front: 100, avgMs: 7}}, fgNow: "game.exe", running: running{own: map[string]int{}},
			onUpdate: func(p Progress) { got = p }}
		s.update(1)
		if got.Game == nil || (got.Game.FPS > 0) != c.want {
			t.Errorf("last frame at %v: %+v", c.last, got.Game)
		}
	}
}

func TestReadRoute(t *testing.T) {
	hops := []Hop{
		{TTL: 1, Addr: "192.168.1.1", Sent: 100, Median: 2},
		{TTL: 2, Addr: "*", Sent: 100, Lost: 100, Note: "silent"},
		{TTL: 3, Addr: "10.48.3.1", Sent: 100, Lost: 40, Median: 5}, // ignores pings to itself
		{TTL: 4, Addr: "188.254.12.33", Sent: 100, Lost: 0, Median: 9},
		{TTL: 5, Addr: "80.1.1.1", Sent: 100, Lost: 10, Median: 48}, // the route goes abroad here
		{TTL: 6, Addr: "80.1.1.2", Sent: 100, Lost: 10, Median: 47},
		{TTL: 7, Addr: "155.133.226.70", Sent: 100, Lost: 11, Median: 52, Note: "target"},
	}
	readRoute(hops)
	if hops[2].LossCounts || hops[2].Note != "rate_limited" {
		t.Errorf("rate limited hop: %+v", hops[2])
	}
	if !hops[4].LossCounts || !hops[4].Jump || hops[3].Jump || hops[5].Jump {
		t.Errorf("loss from hop 5 on, jump at 5: %+v", hops[3:6])
	}
}

// The CPU load is the busy share of the time since the previous reading; the first reading and a
// failed one have nothing to compare with.
func TestReadCPU(t *testing.T) {
	reads := []struct {
		idle, total uint64
		err         error
	}{{1000, 4000, nil}, {1250, 5000, nil}, {0, 0, errors.New("no")}, {1250, 6000, nil}, {1350, 6100, nil}}
	i := 0
	s := &Session{env: Env{CPUTimes: func() (uint64, uint64, error) { r := reads[i]; i++; return r.idle, r.total, r.err }}}
	var prev [2]uint64
	for range reads {
		s.readCPU(&prev)
	}
	want := []int8{-1, 75, -1, 100, 0}
	for k, v := range want {
		if s.cpu[k] != v {
			t.Errorf("reading %d: %d %%, want %d", k, s.cpu[k], v)
		}
	}
	if s.cpuErr == nil {
		t.Error("the failed read is not kept")
	}
}

func TestEchoErrorIsNotLoss(t *testing.T) {
	env := testEnv(fakeNet{}, wifiAdapter, 5)
	env.Echo = func(ip netip.Addr, ttl int, timeout time.Duration) (Reply, bool, error) {
		if ttl == 2 || ttl == 0 && ip == Controls[CtlWorld] {
			return Reply{}, false, errors.New("early return")
		}
		if ttl == 0 && ip == Controls[CtlRU] {
			return Reply{}, false, nil // a real timeout
		}
		return fakeNet{}.echo(ip, ttl, timeout)
	}
	env.MaxTicks = 10
	s, err := Start(t.Context(), env, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-s.Done()
	res := s.Finish(t.Context())
	if l := stats(res, CtlWorld); l.Sent != 0 || l.Lost != 0 || l.State != "unmeasured" || res.Errors["ping"] == "" {
		t.Errorf("failed measurement %+v, errors %v", l, res.Errors)
	}
	if l := stats(res, CtlRU); l.Sent != 10 || l.Lost != 10 {
		t.Errorf("timeouts %+v", l)
	}
	if _, ok := res.Buckets[0].Links[CtlWorld]; ok || !res.Buckets[0].Links[CtlRU].NoReplies || res.Buckets[0].Links[Router].NoReplies {
		t.Errorf("missing, timed out and measured links confused: %+v", res.Buckets)
	}
	if len(res.Trace) < 2 || res.Trace[1].TTL != 3 {
		t.Errorf("trace with a failed second hop %+v", res.Trace)
	}
}

func TestStandInIgnoresLateReply(t *testing.T) {
	wait := make(chan struct{})
	s := Session{pingTo: []netip.Addr{ipServer}, samples: make([][]int32, 1)}
	s.env.Echo = func(ip netip.Addr, ttl int, timeout time.Duration) (Reply, bool, error) {
		<-wait
		return fakeNet{}.echo(ip, ttl, timeout)
	}
	s.ping(0)
	s.mu.Lock()
	s.pingTo[0], s.samples[0][0] = ipCore, skipRTT
	s.mu.Unlock()
	close(wait)
	s.inflight.Wait()
	if s.samples[0][0] != skipRTT {
		t.Error("old server reply counted against its stand-in")
	}
}

func TestMissingPingKeepsTimeSlot(t *testing.T) {
	var last Progress
	s := Session{
		env:   Env{Tick: time.Second, Timeout: time.Second},
		links: []Link{{ID: Router}}, pingTo: []netip.Addr{ipRouter},
		samples:  [][]int32{{0, skipRTT, 24000, lostRTT, skipRTT}},
		running:  running{own: map[string]int{}},
		onUpdate: func(p Progress) { last = p },
	}
	s.update(5)
	if !slices.Equal(last.New[Router], []float64{0, skipRTT, 24, lostRTT, skipRTT}) || last.Links[0].Ms != skipRTT {
		t.Errorf("missing ping moved or labelled as loss: %+v", last)
	}
}
