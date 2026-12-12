package rules_test

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

func TestIPv6SkipsIPv4Ping(t *testing.T) {
	env := (&lab{}).env(nil, nil, nil, nil)
	env.Echo = live.Ping
	r := probe.NewUDPRecorder(time.Now().Add(-1 * time.Minute))
	r.SetPIDs(map[uint32]bool{10: true})
	ip := netip.MustParseAddrPort("[2001:db8::1]:443")
	for i := range 10 {
		r.Add(time.Now().Add(time.Duration(i)*time.Second), 10, ip, 42, false)
		r.Add(time.Now().Add(time.Duration(i)*time.Second), 10, ip, 42, true)
	}
	res := probe.CheckApp(t.Context(), env, "demo.exe", nil, probe.UDPRecording{State: "recorded", Servers: r.Result()}, 10*time.Second, nil, nil)
	s := res.UDP.Servers[0]
	if s.Tries != 0 || s.Lost != 0 || res.Facts()["app.udp_main_ping"] != "" {
		t.Fatal("unsupported ping counted as loss")
	}
}

func TestNameLookupBudget(t *testing.T) {
	env := (&lab{}).env(nil, nil, nil, nil)
	var dial atomic.Int32
	env.Dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
		dial.Add(1)
		return nil, context.DeadlineExceeded
	}
	servers := make([]*probe.AppServer, 60)
	for i := range servers {
		servers[i] = &probe.AppServer{IP: netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}).String(), Port: 443}
	}
	res := probe.CheckApp(t.Context(), env, "demo.exe", servers, probe.UDPRecording{State: "off"}, time.Minute, nil, nil)
	if dial.Load() != 40 || res.Facts()["app.checked"] != "20" {
		t.Fatalf("60 hosts, %d calls checked %s", dial.Load(), res.Facts()["app.checked"])
	}
}

func TestCanceledPings(t *testing.T) {
	servers := make([]*probe.UDPServer, 20)
	for i := range servers {
		servers[i] = &probe.UDPServer{IP: "192.0.2.1"}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	env := (&lab{}).env(nil, nil, nil, nil)
	env.Echo = echoTest
	res := probe.CheckApp(ctx, env, "demo.exe", nil, probe.UDPRecording{State: "recorded", Servers: servers}, time.Minute, nil, nil)
	tries := 0
	for _, s := range res.UDP.Servers {
		tries += s.Tries
	}
	if tries != 0 {
		t.Errorf("pings after cancel: %d", tries)
	}
}

func echoTest(netip.Addr, time.Duration) (time.Duration, bool) { return 0, false }
