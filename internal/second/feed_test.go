package second

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sampleFeed(now time.Time) Feed {
	return Feed{Version: Version, Sites: []Observation{
		{Host: "example.org", At: now, Outcome: "reply", Code: 403, Ms: 392},
		{Host: "other.example.net", At: now, Outcome: "no_reply", Ms: 5001},
	}}
}

func TestConfigure(t *testing.T) {
	for _, raw := range []string{"", "http://example.org/a", "https://example.org", "https://localhost/a", "https://192.168.1.30/status", "https://user@example.com/status", "https://example.com:444/feed", "https://example.com/status?key=x", "https://example.net/status#secret", "file:///tmp/status.json"} {
		if Configure(raw).Provider() != "" {
			t.Error("accepted", raw)
		}
	}
	if Configure("https://example.com/status.json").Provider() != "example.com" {
		t.Fatal("valid URL disabled")
	}
}

func TestSnapshotValidation(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	for _, tc := range []struct {
		name   string
		change func(*Feed)
		want   error
	}{
		{"ok", func(*Feed) {}, nil},
		{"future", func(f *Feed) { f.Sites[0].At = now.Add(time.Minute) }, ErrStale},
		{"old", func(f *Feed) { f.Sites[0].At = now.Add(-181 * time.Second) }, ErrStale},
		{"old unrelated row", func(f *Feed) { f.Sites[1].At = now.Add(-time.Hour) }, nil},
		{"absent", func(f *Feed) { f.Sites[0].Host = "www.example.org" }, ErrMissing},
		{"duplicate", func(f *Feed) { f.Sites[1].Host = "example.org" }, ErrUnavailable},
		{"unknown version", func(f *Feed) { f.Version++ }, ErrUnavailable},
		{"invalid code", func(f *Feed) { f.Sites[0].Code = 99 }, ErrUnavailable},
		{"misleading", func(f *Feed) { f.Sites[0].Outcome = "no_reply" }, ErrUnavailable},
		{"unknown outcome", func(f *Feed) { f.Sites[0].Outcome = "unknown" }, ErrUnavailable},
		{"negative", func(f *Feed) { f.Sites[1].Ms = -1 }, ErrUnavailable},
		{"unknown timestamp", func(f *Feed) { f.Sites[0].At = time.Time{} }, ErrUnavailable},
		{"too many", func(f *Feed) { f.Sites = make([]Observation, MaxSites+1) }, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sampleFeed(now)
			tc.change(&f)
			b, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			got, err := match(b, "example.org", now)
			if !errors.Is(err, tc.want) || err == nil && got != f.Sites[0] {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

// A real TLS exchange confined to loopback. The server sees a fixed request
// even when the person wants two different sites.
func TestLookupLocalTLS(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.ContentLength != 0 || r.Host != "example.com" || strings.Contains(fmt.Sprint(r.Header), "example.org") || r.Header.Get("Cookie") != "" || r.Referer() != "" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.RequestURI, r.Header)
		}
		switch r.RequestURI {
		case "/status.json":
			json.NewEncoder(w).Encode(sampleFeed(time.Now()))
		case "/oversized":
			fmt.Fprint(w, strings.Repeat(" ", maxBytes+1))
		case "/redirect":
			http.Redirect(w, r, "/status.json", 302)
		case "/broken":
			fmt.Fprint(w, "{")
		default:
			t.Error("unexpected URL", r.RequestURI)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	defer tr.CloseIdleConnections()
	for _, test := range []struct{ path, host, want string }{
		{"status.json", "example.org", "reply"}, {"status.json", "other.example.net", "no_reply"},
		{"oversized", "example.org", ""}, {"redirect", "example.org", ""}, {"broken", "example.org", ""},
	} {
		s := Configure("https://example.com/" + test.path)
		s.transport = tr
		got, err := s.Lookup(context.Background(), test.host)
		if got.Outcome != test.want || (err == nil) != (test.want != "") {
			t.Errorf("%v: %+v %v", test, got, err)
		}
	}
	s := Configure("https://example.com/status.json")
	s.transport = tr
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Lookup(ctx, "example.org"); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := s.Lookup(context.Background(), "host.local"); err == nil {
		t.Fatal("tried private host")
	}
	if n := requests.Load(); n != 5 {
		t.Fatal("requests", n)
	}
}
