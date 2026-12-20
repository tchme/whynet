package inspect

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/live"
)

func TestFinishingDuringServiceAttempt(t *testing.T) {
	at := time.Now()
	s := &serviceRecorder{check: serverTest{limit: 2 * time.Second}, current: ServiceSample{At: at}, result: make(chan Attempt, 1)}
	facts := map[string]string{}
	v := s.finish(at.Add(time.Millisecond), facts)
	if v.Stopped != "unfinished" || v.Errors != 0 || len(v.Samples) != 0 || facts["watch.service_partial"] != "true" || facts["watch.service_errors"] != "" {
		t.Fatal(v, facts)
	}
}

func TestWatchServiceTimingsAndThrottle(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.URL.RequestURI() != "/" || r.Method != "HEAD" || r.Header.Get("Cookie") != "" {
			t.Error("wrong request")
		}
		w.WriteHeader([]int{200, 503, 429}[calls.Add(1)-1])
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	s := serverTest{limit: 2 * time.Second, roots: pool, lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}, dial: func(ctx context.Context, n, a string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
	}}
	w := newService("https://example.com/token?secret=1", s)
	now := time.Now()
	tick := func(sec int) *ServiceSample {
		return w.tick(t.Context(), live.MonitorTick{Seconds: sec, RU: "ok", World: "ok"}, now.Add(time.Duration(sec)*time.Second))
	}
	for i := range 3 {
		tick(i * 30)
		timeout := time.Now().Add(4 * time.Second)
		for w.result != nil && time.Now().Before(timeout) {
			tick(i*30 + 1)
			time.Sleep(time.Millisecond)
		}
		tick(i*30 + 29)
		if calls.Load() != int32(i+1) {
			t.Fatal(calls.Load())
		}
	}
	tick(120)
	facts := map[string]string{}
	result := w.finish(now.Add(150*time.Second), facts)
	raw, _ := json.Marshal(result)
	if result.Host != "example.com" || strings.Contains(string(raw), "secret") || result.Success != 1 || result.Errors != 1 || result.Stopped != "limit" || result.WithReplies != 1 || len(result.Samples) != 3 || facts["watch.service_alone"] != "true" || w.result != nil {
		t.Fatal(string(raw), facts)
	}
}
func TestServiceNoUnsafeTargetOrHungLookupRetries(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "http://localhost", "https://u:pw@example.com", "https://example.com:8443", "printer.local"} {
		if (Options{Kind: "monitor", Amount: 15, Host: h}).Valid() || newService(h, defaultServer()) != nil {
			t.Fatal(h)
		}
	}
	entered, exit := make(chan struct{}), make(chan struct{})
	defer close(exit)
	w := newService("example.com", serverTest{limit: time.Second, lookup: func(context.Context, string) ([]netip.Addr, error) {
		close(entered)
		<-exit
		return nil, context.Canceled
	}})
	now := time.Now()
	w.tick(t.Context(), live.MonitorTick{}, now)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("lookup")
	}
	x := w.tick(t.Context(), live.MonitorTick{Seconds: 3}, now.Add(3*time.Second))
	if x == nil || !x.Timeout || w.data.Stopped != "unknown" {
		t.Fatal(x, w.data)
	}
	w.tick(t.Context(), live.MonitorTick{Seconds: 40}, now.Add(40*time.Second))
	if w.result != nil {
		t.Fatal("duplicate worker")
	}
}
