package probe

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func imageBrowser(t *testing.T, events *cdpAgg, hosts string) *SlowFile {
	t.Helper()
	r := events.result()
	r.DomMs = 100
	raw, err := json.Marshal(r)
	if err != nil || strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "1738780123") {
		t.Fatalf("browser evidence retained private data: %s (%v)", raw, err)
	}
	p := prober{ctx: t.Context(), host: "shop.example.com", pageOK: true, hosts: hosts, env: Env{
		Markers: Markers{Ads: []string{"ads.example.com"}, BrowserOwn: []string{"own.example.com"}, LateNoise: []string{"/noise/"}},
		Browser: func(context.Context, string) BrowserResult { return r },
	}}
	p.browser(&Step{Facts: map[string]string{}, Evidence: map[string]any{}})
	return p.image
}

func TestImageDNSBrowser(t *testing.T) {
	const pic = "https://img.example.com/a.png"
	for _, tc := range []struct {
		url, method, end string
		want             bool
	}{
		{pic, "GET", "hung", true},
		{pic + "?t=1738780123", "GET", "hung", true},
		{pic + "?t=1738780123&token=SECRET", "GET", "hung", false},
		{pic + "?t=SECRET", "GET", "hung", false},
		{pic + "?t=1738780123#SECRET", "GET", "hung", false},
		{"https://SECRET@img.example.com/a.png?t=1738780123", "GET", "hung", false},
		{pic, "GET", "stalled", true},
		{pic, "GET", "net::ERR_CONNECTION_RESET", true},
		{pic, "GET", "net::ERR_NAME_NOT_RESOLVED", true},
		{"https://img.example.com:443/a.webp", "GET", "net::ERR_TIMED_OUT", true},
		{pic, "GET", "late", false},
		{pic, "GET", "slow response", true},
		{pic, "GET", "slow queue", false},
		{pic, "GET", "large download", false},
		{pic, "GET", "slow forbidden", false},
		{pic + "?token=SECRET", "GET", "slow response", false},
		{pic, "GET", "recovered", false},
		{pic, "GET", "forbidden", false},
		{pic, "GET", "net::ERR_ABORTED", false},
		{pic, "GET", "net::ERR_BLOCKED_BY_CLIENT", false},
		{pic, "GET", "net::ERR_CERT_DATE_INVALID", false},
		{pic, "GET", "override", false},
		{pic, "POST", "hung", false},
		{pic, "", "hung", false},
		{pic + "?token=SECRET", "GET", "hung", false},
		{pic + "#SECRET", "GET", "hung", false},
		{"https://SECRET@img.example.com/x.png", "GET", "hung", false},
		{"https://img.example.com:8080/a.jpg", "GET", "hung", false},
		{"http://img.example.com/a.jpg", "GET", "hung", false},
		{"https://img.example.com/api", "GET", "hung", false},
		{"https://img.example.com/noise/a.jpg", "GET", "hung", false},
		{"https://ads.example.com/a.jpg", "GET", "hung", false},
		{"https://own.example.com/a.jpg", "GET", "hung", false},
		{"https://files.lan/a.jpg", "GET", "hung", false},
		{"https://127.0.0.1/a.jpg", "GET", "hung", false},
	} {
		t.Run(tc.method+" "+tc.url+" "+tc.end, func(t *testing.T) {
			a := newAgg()
			request := func(id string) {
				a.event("Network.requestWillBeSent", fmt.Appendf(nil, `{"requestId":%q,"type":"Image","request":{"method":%q,"url":%q},"timestamp":1}`, id, tc.method, tc.url))
			}
			request("1")
			hosts := ""
			switch tc.end {
			case "hung":
			case "override":
				hosts = "11.1.1.1 IMG.example.com"
			case "stalled", "forbidden":
				status := map[string]int{"stalled": 200, "forbidden": 403}[tc.end]
				a.event("Network.responseReceived", fmt.Appendf(nil, `{"requestId":"1","response":{"status":%d},"timestamp":2}`, status))
			case "late":
				a.event("Network.loadingFinished", []byte(`{"requestId":"1","timestamp":7}`))
			case "slow response", "slow queue", "large download", "slow forbidden":
				queued, wait, status := 0, 3200, 200
				switch tc.end {
				case "slow queue":
					queued, wait = 3200, 100
				case "large download":
					wait = 100
				case "slow forbidden":
					status = 403
				}
				a.event("Network.responseReceived", fmt.Appendf(nil, `{"requestId":"1","response":{"status":%d,"timing":{"requestTime":1,"proxyStart":-1,"dnsStart":-1,"connectStart":-1,"sendStart":%d,"sendEnd":%d,"receiveHeadersEnd":%d}},"timestamp":4.3}`, status, queued, queued, queued+wait))
				a.event("Network.loadingFinished", []byte(`{"requestId":"1","timestamp":5}`))
			case "recovered":
				a.event("Network.loadingFailed", []byte(`{"requestId":"1","errorText":"net::ERR_TIMED_OUT","timestamp":5}`))
				request("2")
				a.event("Network.loadingFinished", []byte(`{"requestId":"2","timestamp":6}`))
			default:
				a.event("Network.loadingFailed", fmt.Appendf(nil, `{"requestId":"1","errorText":%q,"timestamp":2}`, tc.end))
			}
			a.lastTs = 8
			if got := imageBrowser(t, a, hosts); (got != nil) != tc.want || got != nil && got.URL != noQuery(tc.url) {
				t.Errorf("selected %+v, want eligible %t", got, tc.want)
			}
		})
	}
}

func TestImageDNSVisible(t *testing.T) {
	n := newNetlogParser("www.ozon.ru")
	for _, line := range strings.Split(strings.Replace(testNetlog, `"url":"https://cdn.ozone.ru/a.js"`, `"url":"https://cdn.ozone.ru/a.jpg","method":"GET"`, 1), "\n") {
		n.line([]byte(line))
	}
	if f := imageBrowser(t, n.agg, ""); f == nil || f.Host != "cdn.ozone.ru" {
		t.Fatalf("missing image from a visible browser: %+v", f)
	}
}

func imageProber(t *testing.T) *prober {
	t.Helper()
	p := &prober{ctx: t.Context(), host: "shop.example.com", pageOK: true, ip: "11.0.0.1",
		image: &SlowFile{URL: "https://img.example.com/a.jpg", Host: "img.example.com"},
		res:   &Result{Steps: []Step{{Facts: map[string]string{"br.status": "ok"}}}}}
	p.env.Timeout = 100 * time.Millisecond
	p.env.Lookup = func(context.Context, string) ([]string, error) { return []string{"11.0.0.2"}, nil }
	p.env.LookupDNS = func(context.Context, string, string) ([]string, error) { return []string{"11.0.0.2"}, nil }
	p.env.Dial = func(context.Context, string, string) (net.Conn, error) { return nil, context.DeadlineExceeded }
	return p
}

func TestImageDNSBoundaries(t *testing.T) {
	for _, ip := range []string{"", "127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.1.1", "198.18.1.1", "100.64.0.1", "0.1.2.3",
		"::1", "::ffff:11.0.0.1", "203.0.113.1", "239.255.0.1", "250.0.0.1"} {
		if publicImageIP(ip) {
			t.Errorf("accepted %q", ip)
		}
	}
	for _, name := range []string{"proxy", "fake", "local", "cancel", "challenge", "blank", "off", "missing"} {
		t.Run(name, func(t *testing.T) {
			p := imageProber(t)
			p.env.LookupDNS = func(context.Context, string, string) ([]string, error) {
				t.Error("unexpected public DNS lookup")
				return nil, nil
			}
			switch name {
			case "proxy":
				p.res.Steps[0].Facts["local.proxy"] = "on"
			case "challenge":
				p.res.Steps[0].Facts["br.antibot"] = "true"
			case "blank":
				p.res.Steps[0].Facts["br.blank"] = "true"
			case "local":
				p.ip = "192.168.1.1"
			case "fake":
				p.env.Lookup = func(context.Context, string) ([]string, error) { return []string{"11.0.0.2", "198.18.1.1"}, nil }
			case "cancel":
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				p.ctx = ctx
			case "off":
				p.env.NoContent = true
			case "missing":
				p.image = nil
			}
			s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
			p.content(&s)
			if s.Evidence["image_dns"] != nil || s.Facts["res.image_host"] != "" {
				t.Fatal("unexpected comparison", s)
			}
		})
	}
}

func TestImageDNSSharedAddresses(t *testing.T) {
	p := imageProber(t)
	var calls atomic.Int32
	p.env.LookupDNS = func(ctx context.Context, server, host string) ([]string, error) {
		switch server {
		case "1.1.1.1":
			return []string{"11.0.0.3", "192.168.1.1"}, nil
		case "9.9.9.9":
			panic("resolver failure")
		}
		return []string{"11.0.0.2", "11.0.0.2"}, nil
	}
	p.env.Dial = func(_ context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" || addr != "11.0.0.2:443" {
			t.Errorf("unexpected dial %q %q", network, addr)
		}
		calls.Add(1)
		return nil, context.DeadlineExceeded
	}
	rows := p.compareImageDNS()
	if len(rows) != 4 || calls.Load() != 2 || rows[2].Rounds[0].DNS != "non_public" || rows[3].Rounds[0].DNS != "error" {
		t.Fatalf("calls=%d, rows=%+v", calls.Load(), rows)
	}
	for i := range imageRounds {
		if rows[0].Rounds[i].Tries[0] != rows[1].Rounds[i].Tries[0] {
			t.Error("different results for the same address")
		}
	}
}

func TestImageDNSFacts(t *testing.T) {
	rd := func(ip, outcome string, ms int64) ImageDNSRound {
		return ImageDNSRound{DNS: "ok", IPs: []string{ip}, Tries: []ImageTry{{IP: ip, Result: outcome, Ms: ms}}}
	}
	const a, b, c = "11.0.0.1", "11.0.0.2", "11.0.0.3"
	missed, got, clean := rd(a, "timeout", 5000), rd(a, "ok", 350), rd(b, "ok", 50)
	mixed := ImageDNSRound{DNS: "ok", IPs: []string{a, c}, Tries: []ImageTry{missed.Tries[0], rd(c, "ok", 8).Tries[0]}}
	swapped := ImageDNSRound{DNS: "ok", IPs: []string{c, a}, Tries: []ImageTry{rd(c, "timeout", 5000).Tries[0], got.Tries[0]}}
	noDNS := ImageDNSRound{DNS: "nxdomain"}
	for _, tc := range []struct {
		name               string
		system, alt        []ImageDNSRound
		repeated, separate bool
	}{
		{"repeated misses", []ImageDNSRound{missed, missed}, []ImageDNSRound{clean, clean}, true, true},
		{"some addresses work", []ImageDNSRound{mixed, mixed}, []ImageDNSRound{clean, clean}, true, true},
		{"different address failed each time", []ImageDNSRound{mixed, swapped}, []ImageDNSRound{clean, clean}, true, true},
		{"no address", []ImageDNSRound{noDNS, noDNS}, []ImageDNSRound{clean, clean}, true, true},
		{"only speed differs", []ImageDNSRound{got, got}, []ImageDNSRound{clean, clean}, false, true},
		{"once", []ImageDNSRound{missed, got}, []ImageDNSRound{clean, clean}, false, true},
		{"unstable", []ImageDNSRound{missed, missed}, []ImageDNSRound{clean, rd(b, "timeout", 0)}, true, false},
		{"overlap across rounds", []ImageDNSRound{mixed, missed}, []ImageDNSRound{clean, rd(c, "ok", 10)}, true, false},
		{"same pool", []ImageDNSRound{missed, missed}, []ImageDNSRound{got, got}, true, false},
		{"unfinished", []ImageDNSRound{missed}, []ImageDNSRound{clean}, false, false},
		{"redirect", []ImageDNSRound{missed, rd(a, "http", 12)}, []ImageDNSRound{clean, clean}, false, true},
		{"certificate", []ImageDNSRound{missed, rd(a, "cert_name", 12)}, []ImageDNSRound{clean, clean}, false, true},
		{"wrong type", []ImageDNSRound{missed, rd(a, "not_image", 12)}, []ImageDNSRound{clean, clean}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
			imageDNSFacts(&s, "img.example.com", []ImageDNSRow{{Rounds: tc.system}, {Name: "Google", Server: "8.8.8.8", Rounds: tc.alt}})
			if (s.Facts["res.image_fail_both"] == "true") != tc.repeated || (s.Facts["res.image_alt_clean"] == "true") != tc.separate {
				t.Errorf("facts %v", s.Facts)
			}
			if tc.name == "some addresses work" {
				if s.Facts["res.image_ok_ip"] != c || s.Facts["res.image_failed_ip"] != a {
					t.Errorf("consistent split missing: %v", s.Facts)
				}
			} else if s.Facts["res.image_ok_ip"] != "" || s.Facts["res.image_failed_ip"] != "" {
				t.Errorf("unsupported split: %v", s.Facts)
			}
		})
	}
	s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
	rows := []ImageDNSRow{{Rounds: []ImageDNSRound{missed, missed}},
		{Name: "Google", Server: "8.8.8.8", Rounds: []ImageDNSRound{clean, rd(b, "ok", 300)}},
		{Name: "Cloudflare", Server: "1.1.1.1", Rounds: []ImageDNSRound{rd(c, "ok", 140), rd(c, "ok", 100)}}}
	imageDNSFacts(&s, "img.example.com", rows)
	if rows[1].MedianMs != 175 || rows[2].MedianMs != 120 || s.Facts["res.image_alt"] != "Cloudflare (1.1.1.1)" {
		t.Errorf("ranked by fastest single try: %v", s.Facts)
	}
}

func TestImageFailureStages(t *testing.T) {
	p := imageProber(t)
	const ip = "11.0.0.2"
	if got := p.imageTry(t.Context(), ip); got.FailedAt != "connect" || got.Result != "timeout" {
		t.Fatal(got)
	}
	p.env.Dial = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		t.Cleanup(func() { server.Close() })
		return client, nil
	}
	if got := p.imageTry(t.Context(), ip); got.FailedAt != "tls" || got.Result != "timeout" {
		t.Fatal(got)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/body.png" {
			w.Header().Set("Content-Length", "200")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	p.env.Timeout = 500 * time.Millisecond
	p.env.RootCAs = x509.NewCertPool()
	p.env.RootCAs.AddCert(server.Certificate())
	p.env.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	for path, stage := range map[string]string{"headers.png": "wait", "body.png": "download"} {
		p.image.URL = "https://example.com/" + path
		if got := p.imageTry(t.Context(), ip); got.FailedAt != stage || got.Result != "timeout" {
			t.Errorf("%s: %+v", path, got)
		}
	}
}

func TestImageDNSHTTP(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large.png":
			// A server can ignore Range. The local read limit must still hold.
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "\x89PNG\r\n\x1a\n"+strings.Repeat("x", 2*imageLimit))
		case "/redirect.png":
			http.Redirect(w, r, "/should-not-load.png", http.StatusFound)
		case "/limited.png":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			t.Errorf("unexpected request %q", r.URL)
		}
	}))
	defer server.Close()
	p := imageProber(t)
	p.env.Timeout = time.Second
	p.env.RootCAs = x509.NewCertPool()
	p.env.RootCAs.AddCert(server.Certificate())
	p.env.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "11.0.0.2:443" {
			t.Errorf("wrong target %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	for _, tc := range []struct {
		url, result string
		http, bytes int
	}{
		{"https://example.com/large.png", "ok", 200, imageLimit},
		{"https://example.com/redirect.png", "http", 302, 0},
		{"https://example.com/limited.png", "http", 429, 0},
		{"https://example.net/large.png", "cert_name", 0, 0},
	} {
		p.image.URL = tc.url
		got := p.imageTry(t.Context(), "11.0.0.2")
		if got.Result != tc.result || got.HTTP != tc.http || got.Bytes != tc.bytes {
			t.Errorf("%s: %+v", tc.url, got)
		}
	}
}

func TestImageDNSStopped(t *testing.T) {
	p := imageProber(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.ctx = ctx
	p.env.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		cancel()
		return nil, ctx.Err()
	}
	if rows := p.compareImageDNS(); rows != nil {
		t.Fatal("cancellation became an image failure", rows)
	}
	p = imageProber(t)
	p.env.Dial = func(context.Context, string, string) (net.Conn, error) { panic("not a network failure") }
	rows := p.compareImageDNS()
	if len(rows) == 0 || rows[0].Rounds[0].Tries[0].Result != "error" || rows[0].Rounds[0].networkFailure() {
		t.Fatal("missing or misleading panic result", rows)
	}
}

func TestImagePrefix(t *testing.T) {
	svg := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/svg+xml; charset=utf-8"}}}
	if !imagePrefix(svg, []byte(`<?xml version="1.0"?><!-- logo --><svg xmlns="http://www.w3.org/2000/svg"/>`)) ||
		imagePrefix(svg, []byte(`<html><body><svg/></body></html>`)) || imagePrefix(svg, nil) {
		t.Error("SVG must be the root of the image document")
	}
	b := []byte("\x89PNG\r\n\x1a\nxxxxxxxx")
	for _, tc := range []struct {
		status       int
		contentRange string
		body         []byte
		want         bool
	}{
		{200, "", b, true}, {206, "bytes 0-15/16", b, true}, {206, "bytes 0-15/20", b, false},
		{206, "bytes 8-23/24", b, false}, {206, "", b, false}, {200, "", nil, false},
		{200, "", []byte("<html>sign in</html>"), false}, {200, "", []byte("\x00\x00\x00\x18ftypavif"), true},
	} {
		r := &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Range": []string{tc.contentRange}, "Content-Type": []string{"image/png"}}}
		if imagePrefix(r, tc.body) != tc.want {
			t.Errorf("status %d range %q body %q, want %t", tc.status, tc.contentRange, tc.body, tc.want)
		}
	}
}
