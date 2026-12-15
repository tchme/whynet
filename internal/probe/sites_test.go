package probe

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// sitesEnv is a fake network of n sites (s0.test ...) plus the one real server, example.com, that
// serves the Cloudflare-style trace. Every other address refuses the connection at once.
func sitesEnv(t *testing.T, n int) (Env, *atomic.Int32) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cf-Ray", "1-FRA")
		if r.URL.Path == "/cdn-cgi/trace" {
			fmt.Fprint(w, "ip=203.0.113.9\nloc=DE\ncolo=FRA\n")
			return
		}
		fmt.Fprint(w, "<title>ok</title>")
	}))
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())

	var inflight, peak atomic.Int32
	env := Env{
		Timeout: time.Second, RootCAs: pool,
		Lookup: func(_ context.Context, host string) ([]string, error) {
			now := inflight.Add(1)
			defer inflight.Add(-1)
			for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
			}
			time.Sleep(20 * time.Millisecond)
			if host == "example.com" {
				return []string{"10.0.0.99"}, nil
			}
			return []string{"10.0.0.1"}, nil
		},
		DoH: func(context.Context, string) (DoHAnswer, error) { return DoHAnswer{}, ErrNXDomain },
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr == "10.0.0.99:443" {
				return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
			}
			return nil, errors.New("connection refused")
		},
		Local: func(context.Context, string, Markers) Local {
			return Local{
				Facts:    map[string]string{"local.net": "ok", "local.dpi_tool": "zapret", "local.dpi_listed": "false"},
				Evidence: map[string]any{"adapters": []string{"eth0"}},
				DPILists: map[string]string{"list-general.txt": "s3.test\n"},
				Hosts:    "127.0.0.1 s5.test # test\n",
			}
		},
	}
	for i := range n {
		env.Markers.Popular = append(env.Markers.Popular, PopularSite{Host: fmt.Sprintf("s%d.test", i), Zone: "ru"})
	}
	env.Markers.Popular = append(env.Markers.Popular, PopularSite{Host: "example.com", Zone: "world"})
	return env, &peak
}

func TestRunSites(t *testing.T) {
	env, peak := sitesEnv(t, 11)
	var calls atomic.Int32
	local := env.Local
	env.Local = func(ctx context.Context, host string, m Markers) Local {
		calls.Add(1)
		if host != "" {
			t.Errorf("the shared local step asked about %q, want no site", host)
		}
		return local(ctx, host, m)
	}
	var seen []string
	var mu sync.Mutex
	res := RunSites(context.Background(), env, func(c SiteCheck) {
		mu.Lock()
		seen = append(seen, c.Host)
		mu.Unlock()
	})

	if n := calls.Load(); n != 1 {
		t.Errorf("local step ran %d times, want once for all sites", n)
	}
	if len(res.Sites) != 12 || len(seen) != 12 {
		t.Fatalf("sites %d, reported %d, want 12", len(res.Sites), len(seen))
	}
	for i, s := range res.Sites {
		if want := env.Markers.Popular[i].Host; s.Host != want || s.Check == nil || s.Check.Host != want {
			t.Errorf("site %d = %+v, want %s finished, in the list's order", i, s, want)
		}
	}
	if p := peak.Load(); p > parallel || p < 2 {
		t.Errorf("sites checked at once: peak %d, want 2..%d", p, parallel)
	}

	shared := res.Steps[0]
	if shared.ID != "local" || shared.Evidence["adapters"] == nil {
		t.Errorf("shared step = %+v, want the local step with the adapters", shared)
	}
	for _, k := range []string{"local.hosts_entry", "local.dpi_listed"} {
		if _, ok := shared.Facts[k]; ok {
			t.Errorf("the shared step has %s: it is about a site", k)
		}
	}
	for _, s := range res.Sites {
		f, ev := s.Check.Facts(), s.Check.Steps[0].Evidence
		if ev["adapters"] != nil {
			t.Errorf("%s: per-site evidence repeats the adapters", s.Host)
		}
		wantHosts, wantListed := s.Host == "s5.test", s.Host == "s3.test"
		if f["local.hosts_entry"] != fmt.Sprint(wantHosts) || (ev["hosts_lines"] != nil) != wantHosts {
			t.Errorf("%s: hosts_entry %q, lines %v", s.Host, f["local.hosts_entry"], ev["hosts_lines"])
		}
		if f["local.dpi_listed"] != fmt.Sprint(wantListed) || (ev["listed_in"] != nil) != wantListed {
			t.Errorf("%s: dpi_listed %q, listed_in %v", s.Host, f["local.dpi_listed"], ev["listed_in"])
		}
		if f["res.checked"] != "0" {
			t.Errorf("%s: content servers were checked: %v", s.Host, f)
		}
	}
	if res.Mask["203.0.113.9"] == "" {
		t.Errorf("the address a site sees must reach the shared mask: %v", res.Mask)
	}
}

func TestRunSitesStops(t *testing.T) {
	env, _ := sitesEnv(t, 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// example.com has no address and ends at once; every other site hangs in Dial until the context ends
	env.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	env.Lookup = func(_ context.Context, host string) ([]string, error) {
		if host == "example.com" {
			return nil, errors.New("no such host")
		}
		return []string{"10.0.0.1"}, nil
	}
	start := time.Now()
	finished := 0
	res := RunSites(ctx, env, func(c SiteCheck) {
		finished++
		cancel()
	})
	if d := time.Since(start); d > time.Second {
		t.Errorf("RunSites took %v after the cancel, want under a second", d)
	}
	if finished != 1 {
		t.Fatalf("%d sites finished, want only the one before the cancel", finished)
	}
	done, open := 0, 0
	for _, s := range res.Sites {
		if s.Check != nil {
			done++
		} else {
			open++
		}
	}
	if done != 1 || open != len(res.Sites)-1 {
		t.Errorf("finished %d, unfinished %d, want 1 kept and the rest unjudged", done, open)
	}
}

func TestRunSitesPanic(t *testing.T) {
	env, _ := sitesEnv(t, 2)
	env.Local = func(context.Context, string, Markers) Local { panic("boom") }
	res := RunSites(context.Background(), env, nil)
	if res.Steps[0].Status != "error" || res.Steps[0].Evidence["panic"] == nil {
		t.Errorf("local step = %+v, want status error with the panic", res.Steps[0])
	}
	for _, s := range res.Sites {
		if s.Check == nil {
			t.Errorf("%s was not checked after the local step panicked", s.Host)
		}
	}
}
