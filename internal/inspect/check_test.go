package inspect

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestSeriesStalledResolverStopsWithoutRetry(t *testing.T) {
	blocked, returned := make(chan struct{}), make(chan struct{})
	s := serverTest{limit: 50 * time.Millisecond, lookup: func(context.Context, string) ([]netip.Addr, error) {
		defer close(returned)
		<-blocked
		return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
	}, dial: func(context.Context, string, string) (net.Conn, error) {
		t.Error("ran past timeout")
		return nil, context.Canceled
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	r := s.run(ctx, "example.com", 10, nil)
	close(blocked)
	<-returned
	if r == nil || len(r.Attempts) != 1 || r.Timeouts != 1 || r.Attempts[0].Stage != "unknown" || r.facts()["series.partial"] != "true" {
		t.Fatal(r)
	}
}

func TestSeriesSkipsInternalTargets(t *testing.T) {
	for _, bad := range []string{"100.64.5.1", "198.18.0.1", "example.lan", "internal.corp", "10.1.1.1", "::ffff:10.1.1.1", "http://[fe80::1%25zone]/", "192.0.2.1"} {
		if s := ServerHost(bad); s != "" {
			t.Errorf("%q became %q", bad, s)
		}
	}
	s := serverTest{limit: time.Second, lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("::1")}, nil
	}, dial: func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("connected to an internal address")
		return nil, nil
	}}
	r := s.run(t.Context(), "example.com", 30, nil)
	if len(r.Attempts) != 1 || r.Attempts[0].Stage != "unavailable" || r.facts()["series.partial"] != "true" {
		t.Fatal(r)
	}
}

func TestToolOptions(t *testing.T) {
	for _, s := range []string{"", "localhost", "ftp://invalid.test", "https://u:pw@example.org", "::1", "file:///tmp/1", "https://example.org:8080", "192.168.1.1", "127.0.0.1", "host.local", "https://[fe80::1]/"} {
		if (Options{"series", 10, s}).Valid() {
			t.Errorf("accepted %q", s)
		}
	}
	if ServerHost("example.org/login?next=https://example.com") != "example.org" {
		t.Fatal("URL in query overrode the page host")
	}
	if ServerHost("https://Example.org/folder?private=123#frag") != "example.org" || ServerHost("[2001:4860:4860::8888]") != "2001:4860:4860::8888" {
		t.Fatal("normalization")
	}
	for _, o := range []Options{{"monitor", 2, ""}, {"journal", 12, ""}, {"series", 9, "example.org"}, {"series", 31, "example.org"}, {"journal", 1, "ignored"}, {"other", 10, ""}} {
		if o.Valid() {
			t.Errorf("accepted %+v", o)
		}
	}
}
func TestJournalSelection(t *testing.T) {
	now := time.Now()
	j := readJournal(t.Context(), now, 1, func(ctx context.Context, s logSource, h int) logRead {
		if !strings.Contains(s.filter(h), "3600000") || !strings.Contains(s.filter(h), s.provider) {
			t.Error("wrong filter")
		}
		switch s.key {
		case "wifi":
			panic("log unavailable")
		case "adapter":
			if !strings.Contains(s.filter(h), "ClassGuid") {
				t.Error("unfiltered device events")
			}
			return logRead{state: "denied"}
		case "network":
			return logRead{[]JournalEntry{{At: now.Add(-time.Minute), Kind: "disconnected"}, {At: now.Add(-2 * time.Hour), Kind: "disconnected"}, {At: now.Add(time.Hour), Kind: "connected"}}, "ok"}
		case "wake":
			return logRead{[]JournalEntry{{At: now.Add(-2 * time.Minute), Kind: "wake"}}, "ok"}
		}
		return logRead{state: "ok"}
	})
	if len(j.Entries) != 2 || j.Entries[0].Kind != "wake" || !j.Entries[1].AfterWake || j.Coverage["wifi"] != "unavailable" || j.facts()["log.partial"] != "true" {
		t.Fatalf("bad journal %+v", j)
	}
	b, _ := json.Marshal(j)
	if strings.Contains(string(b), "ClassGuid") || strings.Contains(string(b), "log unavailable") {
		t.Fatal("raw metadata disclosed")
	}
}
func TestHTTPSOnlySeries(t *testing.T) {
	var count int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.URL.RequestURI() != "/" || r.Method != "HEAD" || r.TLS.ServerName != "example.com" || r.Header.Get("Cookie") != "" {
			t.Error("unsafe request")
		}
		w.Header().Set("Set-Cookie", "secret=value")
		w.Header().Set("Location", "https://other.invalid/private")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	s := serverTest{limit: 2 * time.Second, roots: pool,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.1.1.2")}, nil
		},
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			count++
			if !strings.HasSuffix(addr, ":443") {
				t.Error("wrong port")
			}
			if strings.HasPrefix(addr, "1.1.1.2:") {
				return nil, context.DeadlineExceeded
			}
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		}}
	n := 0
	r := s.run(t.Context(), "example.com", 10, func(p Progress) {
		n++
		if p.Attempt.Number != n {
			t.Error("progress")
		}
	})
	if r.Success != 5 || count != 10 || r.Timeouts != 5 || r.MedianMs < 1 || r.WorstMs < r.MedianMs || r.facts()["series.split"] != "true" {
		t.Fatalf("results %+v", r)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "secret") {
		t.Fatal("raw URL/cookie")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if s.run(ctx, "example.com", 10, func(Progress) { cancel() }) != nil {
		t.Fatal("cancel returned incomplete result")
	}
}
func TestSeriesThrottledOrUnsupported(t *testing.T) {
	for _, code := range []int{429, 405} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
			defer srv.Close()
			pool := x509.NewCertPool()
			pool.AddCert(srv.Certificate())
			s := serverTest{limit: time.Second, roots: pool, lookup: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("1.1.1.3")}, nil
			},
				dial: func(ctx context.Context, n, a string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
				}}
			r := s.run(t.Context(), "example.com", 10, nil)
			if r.Success != 0 || r.Timeouts != 0 || len(r.Attempts) != 1 || r.Attempts[0].Stage != "http" {
				t.Fatal(r)
			}
		})
	}
}
