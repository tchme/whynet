package live

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/probe"
)

func loadSample(value float64) *LoadPings {
	p := &LoadPings{Samples: []float64{value, value, value, value, value, value}}
	p.summarize()
	return p
}

func TestLoadFacts(t *testing.T) {
	phase := func(name string, link, ru, world float64) LoadPhase {
		return LoadPhase{Name: name, State: "ok", Pings: map[string]*LoadPings{Router: loadSample(link), CtlRU: loadSample(ru), CtlWorld: loadSample(world)}}
	}
	p := []LoadPhase{phase("idle", 2, 10, 30), phase("download", 2, 32, 31), phase("upload", 24, 65, 56)}
	f := loadFacts(p)
	if f["load.download"] != "similar" || f["load.upload"] != "higher" || f["load.upload_router"] != "higher" {
		t.Fatalf("facts %v", f)
	}
	p[2].State = "short"
	if f := loadFacts(p); f["load.upload"] != "" {
		t.Fatal("short transfer used")
	}
	p[2] = phase("upload", 0, 91, 31)
	if f := loadFacts(p); f["load.upload"] != "mixed" {
		t.Fatal("disagreement ignored")
	}
	p[2].Pings[CtlRU] = &LoadPings{Samples: []float64{1, 1, -1, -1, 1, 1, 1}}
	p[2].Pings[CtlRU].summarize()
	if f := loadFacts(p); f["load.loss"] != "true" || f["load.upload"] != "" {
		t.Fatalf("loss %v", f)
	}
	p[2].Pings[CtlRU] = loadSample(-1)
	if f := loadFacts(p); f["load.loss"] != "true" || f["load.upload"] != "" {
		t.Fatalf("all loaded replies lost %v", f)
	}
	p[0].Pings[CtlRU] = loadSample(-1)
	if f := loadFacts(p); f["load.loss"] != "" {
		t.Fatalf("unresponsive before test %v", f)
	}
	p[0] = phase("idle", 2, 0, 0.5)
	if f := loadFacts(p); f["load.local_answers"] != "true" || f["load.upload"] != "" {
		t.Fatal("VPN pings treated as internet")
	}
}

func TestLoadTrafficBudget(t *testing.T) {
	var down, up atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("cookie")
		}
		switch r.URL.Path {
		case "/__down":
			n, err := strconv.Atoi(r.URL.Query().Get("bytes"))
			if err != nil || n > 8<<20 || n <= 0 || r.Method != "GET" {
				t.Error("download")
				return
			}
			down.Add(int64(n))
			buf := make([]byte, 128<<10)
			for n > 0 {
				k := min(n, len(buf))
				n -= k
				if _, err := w.Write(buf[:k]); err != nil {
					return
				}
				time.Sleep(3 * time.Millisecond)
			}
		case "/__up":
			n, err := io.Copy(io.Discard, r.Body)
			if err != nil || n != r.ContentLength || r.Method != "POST" {
				t.Error("upload")
			}
			up.Add(n)
		}
	}))
	defer s.Close()
	env := testEnv(fakeNet{}, []probe.Adapter{{Index: 1, Gateways: []string{"192.168.1.1"}}}, 1)
	l := loadTest{env: env, client: s.Client(), origin: s.URL, idle: 50 * time.Millisecond, loaded: 2 * time.Second, interval: 5 * time.Millisecond}
	if l.run(t.Context(), 17, nil) != nil {
		t.Fatal("invalid budget accepted")
	}
	r := l.run(t.Context(), 16, nil)
	if len(r.Phases) != 3 || down.Load() != 8<<20 || up.Load() != 8<<20 || r.Phases[1].Bytes != 8<<20 || r.Phases[2].Bytes != 8<<20 {
		t.Fatalf("budget %+v", r)
	}
	if r.Phases[1].State != "ok" || !r.Phases[1].Pings[Router].Enough() {
		t.Fatalf("not measured %+v", r.Phases[1])
	}
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now()
	if l.run(ctx, 16, func(name string) {
		if name == "download" {
			cancel()
		}
	}) != nil || time.Since(start) > time.Second {
		t.Fatal("cancel")
	}
}

func TestLoadFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer s.Close()
	l := loadTest{client: s.Client(), origin: s.URL, interval: 2 * time.Millisecond, idle: 15 * time.Millisecond, loaded: time.Second,
		env: Env{Echo: func(netip.Addr, int, time.Duration) (Reply, bool, error) { panic("echo unavailable") }}}
	r := l.run(t.Context(), 16, nil)
	for _, p := range r.Phases[1:] {
		if p.State != "failed" || p.Status != 403 {
			t.Fatalf("rejected endpoint %+v", p)
		}
	}
	if len(r.Facts) != 0 {
		t.Fatal("failed run inferred a working network")
	}
}

func TestLoadSkipsFailedMeasurements(t *testing.T) {
	l := loadTest{interval: 3 * time.Millisecond, idle: 70 * time.Millisecond}
	l.env.Echo = func(ip netip.Addr, _ int, _ time.Duration) (Reply, bool, error) {
		switch ip {
		case ipISP:
			panic("ICMP unavailable")
		case ipCore:
			return Reply{}, false, context.Canceled
		default:
			return Reply{}, false, nil
		}
	}
	p := l.phase(t.Context(), "idle", map[string]netip.Addr{Router: ipRouter, CtlWorld: ipCore, CtlRU: ipISP}, 0)
	if ping := p.Pings[Router]; ping.Lost == 0 || ping.Lost != len(ping.Samples) {
		t.Errorf("actual timeouts %+v", ping)
	}
	for _, id := range []string{CtlWorld, CtlRU} {
		if ping := p.Pings[id]; ping.Lost != 0 || len(ping.Samples) != 0 || ping.Enough() {
			t.Errorf("%s failed measurements counted as loss %+v", id, ping)
		}
	}
}
