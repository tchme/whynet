package inspect

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAssetContentAndLimits(t *testing.T) {
	var count atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.Method != "GET" || r.Host != "example.com" || r.URL.RawQuery != "" || r.Header.Get("Range") != "bytes=0-511" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Error("unexpected request headers or URL")
		}
		w.Header().Set("Content-Type", "image/jpeg")
		switch r.URL.Path {
		case "/cover":
			w.Header().Set("Content-Range", "bytes 0-511/8000")
			w.WriteHeader(206)
			w.Write([]byte("\xff\xd8\xff" + strings.Repeat("x", 509)))
		case "/script":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.Write([]byte("/*! jQuery v3.7.1 |" + strings.Repeat("a", 40000)))
		case "/expired":
			w.WriteHeader(404)
		case "/throttle":
			w.WriteHeader(429)
		case "/redirect":
			http.Redirect(w, r, "/cover", 302)
		case "/short":
			w.Write([]byte("\xff\xd8\xff"))
		case "/wrong":
			w.Write([]byte("<html>" + strings.Repeat("a", 100) + "</html>"))
		case "/offset":
			w.Header().Set("Content-Range", "bytes 100-611/8000")
			w.WriteHeader(206)
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	s := serverTest{limit: 3 * time.Second, roots: pool, lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("1.1.1.1")}, nil
	}, dial: func(ctx context.Context, n, h string) (net.Conn, error) {
		if h != "1.1.1.1:443" {
			t.Errorf("dialled %s", h)
		}
		return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
	}}
	for path, want := range map[string]string{"cover": "ok", "script": "ok", "short": "body", "wrong": "content", "redirect": "http", "expired": "http", "throttle": "http", "offset": "content"} {
		a := cdnAsset{"example.com", "/" + path, path}
		r := s.tryAsset(t.Context(), a)
		if len(r.Attempts) != 1 || r.Attempts[0].Stage != want || r.Attempts[0].Status == 0 {
			t.Errorf("%s: %+v", path, r)
		}
	}
	if count.Load() != 8 {
		t.Fatal(count.Load())
	}
	// A failed first path may still leave a usable image. The second lookup
	// contains another IPv6 address before the working IPv4 address.
	dial := s.dial
	s.dial = func(ctx context.Context, n, h string) (net.Conn, error) {
		if strings.HasPrefix(h, "[") {
			return nil, errors.New("no IPv6 route")
		}
		return dial(ctx, n, h)
	}
	s.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("2606:4700:4700::1111"), netip.MustParseAddr("2606:4700:4700::1001"), netip.MustParseAddr("1.1.1.1")}, nil
	}
	result := s.tryAsset(t.Context(), cdnAsset{"example.com", "/cover", "cover"})
	if len(result.Attempts) != 2 || result.Attempts[0].Stage != "tcp" || result.Attempts[1].Stage != "ok" || result.Attempts[1].Status != 206 || count.Load() != 9 {
		t.Fatal(result)
	}
}

func TestAssetRetryAndDeadline(t *testing.T) {
	var dialed []string
	s := serverTest{limit: time.Second, lookup: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}, nil
	}, dial: func(ctx context.Context, n, h string) (net.Conn, error) {
		dialed = append(dialed, h)
		return nil, errors.New("lab")
	}}
	r := s.tryAsset(t.Context(), samples[0])
	if len(r.Attempts) != 2 || r.Attempts[0].Stage != "tcp" || dialed[0] == dialed[1] {
		t.Fatal(r, dialed)
	}
	s.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("198.18.1.1")}, nil
	}
	if x := s.tryAsset(t.Context(), samples[1]); len(x.Attempts) != 1 || x.Attempts[0].Stage != "standin" || len(dialed) != 2 {
		t.Fatal(x, dialed)
	}
	hold := make(chan struct{})
	defer close(hold)
	s.lookup = func(context.Context, string) ([]netip.Addr, error) { <-hold; return nil, nil }
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	rows := s.assets(ctx, samples[:])
	if len(rows) != len(samples) || time.Since(start) > time.Second {
		t.Fatal(rows)
	}
	for i, x := range rows {
		if x.Host != samples[i].host || len(x.Attempts) != 0 {
			t.Fatal(x)
		}
	}
}

func TestAssetRetryChangesFamily(t *testing.T) {
	v6, v6b, v4, v4b := netip.MustParseAddr("2606:4700:4700::1111"), netip.MustParseAddr("2606:4700:4700::1001"), netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("1.0.0.1")
	for _, tc := range []struct {
		initial, fresh []netip.Addr
		want           netip.Addr
	}{
		{[]netip.Addr{v6, v6b, v4}, []netip.Addr{v6b, v4}, v4},
		{[]netip.Addr{v4, v4b, v6}, []netip.Addr{v4b, v6}, v6},
		{[]netip.Addr{v6, v4}, []netip.Addr{v6, v6b}, v6b},
		{[]netip.Addr{v4, v6}, []netip.Addr{netip.IPv6Loopback(), v4b}, v4b},
	} {
		lookups := 0
		s := serverTest{limit: time.Second, lookup: func(context.Context, string) ([]netip.Addr, error) {
			lookups++
			if lookups == 1 {
				return tc.initial, nil
			}
			return tc.fresh, nil
		}, dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("unavailable") }}
		row := s.tryAsset(t.Context(), samples[0])
		if lookups != 2 || len(row.Attempts) != 2 || row.Attempts[0].IP != tc.initial[0].String() || row.Attempts[1].IP != tc.want.String() {
			t.Error(row)
		}
	}
}
