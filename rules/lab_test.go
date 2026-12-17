package rules_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"whynet/internal/probe"
	"whynet/rules"
)

// The lab is a fake network: each "ip:port" leads to a real local server or a scripted failure.
// httptest certificates are valid for example.com, so that is the site under test.
type lab struct {
	routes map[string]string // addr -> real local addr | "refused"; unknown addrs time out
	pool   *x509.CertPool
}

func (l *lab) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if network == "udp" {
		addr = "udp " + addr
	}
	to, ok := l.routes[addr]
	switch {
	case !ok:
		<-ctx.Done() // a black hole, like a dropped SYN
		return nil, ctx.Err()
	case to == "refused":
		// a real refused connection on Windows loopback takes ~2 s of SYN retries, so it is scripted
		return nil, &net.OpError{Op: "dial", Net: network, Err: os.NewSyscallError("connectex", syscall.Errno(10061))}
	}
	return (&net.Dialer{}).DialContext(ctx, network, to)
}

func (l *lab) env(sys []string, sysErr error, doh []string, dohErr error) probe.Env {
	_, markers, _ := rules.Load()
	env := probe.Env{
		Lookup: func(context.Context, string) ([]string, error) { return sys, sysErr },
		DoH: func(context.Context, string) (probe.DoHAnswer, error) {
			return probe.DoHAnswer{Server: "lab", IPs: doh}, dohErr
		},
		Dial: l.dial,
		Local: func(context.Context, string, probe.Markers) probe.Local {
			return probe.Local{Facts: map[string]string{"local.net": "ok"}}
		},
		RootCAs: l.pool,
		Timeout: 300 * time.Millisecond,
		Markers: markers,
	}
	env.QUIC = func(ctx context.Context, ip, host string) probe.QUICTry {
		return probe.QUICAttempt(ctx, env, net.JoinHostPort(ip, "443"), host)
	}
	return env
}

func serve(t *testing.T, code int, body string) *httptest.Server {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// dpiServer resets the connection when the ClientHello names blocked, like an ISP's DPI. With
// closeOthers it also closes (no RST) every other name, as a balancer without a certificate for it does.
func dpiServer(t *testing.T, cert tls.Certificate, blocked string, closeOthers bool) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert},
					GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
						switch {
						case h.ServerName == blocked:
							c.(*net.TCPConn).SetLinger(0) // close with RST
							c.Close()
						case closeOthers:
							c.Close()
						}
						return nil, nil
					}})
				tc.Handshake()
				tc.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

func TestLab(t *testing.T) {
	good := serve(t, 200, "<title>ok</title>")
	broken := serve(t, 502, "bad gateway")
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "Доступ ограничен, см. eais.rkn.gov.ru")
	}))
	t.Cleanup(stub.Close)
	plain := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv.Listener.Addr().String()
	}
	// An unlisted stub, built like ER-Telecom's: the law's text after ~70 KB of inline styles, with
	// both kinds of non-breaking space inside the phrase.
	lawStub := plain(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Стоп</title><style>"+strings.Repeat("a{}", 24000)+"</style></head><body>"+
			"Доступ&nbsp;к сайту ограничен на основании закона «Об информации, информационных технологиях и&nbsp;о"+string(rune(0xa0))+"защите информации»</body></html>")
	})
	// The same kind of page in windows-1251, with no charset named anywhere.
	oldStub := plain(func(w http.ResponseWriter, r *http.Request) {
		b, _ := charmap.Windows1251.NewEncoder().String("<html><title>Стоп</title>Доступ к сайту ограничен на основании закона 149-ФЗ</html>")
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, b)
	})
	toOther := plain(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://stop.isp.test/", http.StatusFound)
	})
	toOwn := plain(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://www.example.com/", http.StatusFound)
	})
	other := plain(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<title>Стоп</title>") })
	own := plain(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Аккаунт заблокирован</title>")
	})
	pool := x509.NewCertPool()
	pool.AddCert(good.Certificate())
	limited := serve(t, 429, "Too Many Requests")
	pool.AddCert(broken.Certificate())
	pool.AddCert(limited.Certificate())
	dpi := dpiServer(t, good.TLS.Certificates[0], "example.com", false)
	balancer := dpiServer(t, good.TLS.Certificates[0], "example.com", true)

	h3 := h3Server(t, good.TLS.Certificates[0])
	other3, _ := labCert(t, "stop.isp.test")
	offers := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"; ma=86400`)
	}))
	offers.StartTLS()
	t.Cleanup(offers.Close)

	l := &lab{pool: pool, routes: map[string]string{
		"10.0.0.1:443":       good.Listener.Addr().String(),
		"10.0.0.2:443":       dpi,
		"10.0.0.3:443":       dpi,
		"10.0.0.3:80":        stub.Listener.Addr().String(),
		"10.0.0.4:443":       "refused",
		"10.0.0.5:443":       broken.Listener.Addr().String(),
		"10.0.0.6:443":       balancer,
		"10.0.0.7:443":       limited.Listener.Addr().String(),
		"10.0.0.8:443":       dpi,
		"10.0.0.8:80":        lawStub,
		"10.0.0.12:443":      dpi,
		"10.0.0.12:80":       oldStub,
		"10.0.0.10:443":      dpi,
		"10.0.0.10:80":       toOther,
		"stop.isp.test:80":   other,
		"10.0.0.11:443":      dpi,
		"10.0.0.11:80":       toOwn,
		"www.example.com:80": own,
		// HTTP/3: "udp ip:443" leads to a QUIC server on loopback
		"10.0.0.13:443": dpi, "udp 10.0.0.13:443": h3,
		"10.0.0.14:443": balancer, "udp 10.0.0.14:443": h3,
		"udp 10.0.0.15:443": h3,
		"10.0.0.16:443":     dpi, "udp 10.0.0.16:443": quicCut(t),
		"10.0.0.17:443": dpi, "udp 10.0.0.17:443": h3Server(t, other3),
		"10.0.0.18:443": offers.Listener.Addr().String(),
	}}
	ip := func(s ...string) []string { return s }
	notFound := &net.DNSError{Err: "no such host", Name: "example.com", IsNotFound: true}

	cases := []struct {
		name, site string
		env        probe.Env
		want       string
	}{
		{"HTTPS works without browser", "example.com", l.env(ip("10.0.0.1"), nil, ip("10.0.0.1"), nil), "http_reached"},
		{"DPI cuts the name", "example.com", l.env(ip("10.0.0.2"), nil, ip("10.0.0.2"), nil), "sni_blocked"},
		{"ISP stub over HTTP", "example.com", l.env(ip("10.0.0.3"), nil, ip("10.0.0.3"), nil), "isp_stub"},
		{"spoofed DNS", "example.com", l.env(ip("10.0.0.9"), nil, ip("10.0.0.1"), nil), "dns_spoofed"},
		{"DPI cuts the name, the server closes the neutral one", "example.com", l.env(ip("10.0.0.6"), nil, ip("10.0.0.6"), nil), "sni_suspected"},
		{"HTTP 429", "example.com", l.env(ip("10.0.0.7"), nil, ip("10.0.0.7"), nil), "rate_limited"},
		{"unlisted stub, known by the law's text", "example.com", l.env(ip("10.0.0.8"), nil, ip("10.0.0.8"), nil), "isp_stub"},
		{"unlisted stub in windows-1251", "example.com", l.env(ip("10.0.0.12"), nil, ip("10.0.0.12"), nil), "isp_stub"},
		{"unlisted stub on another site", "example.com", l.env(ip("10.0.0.10"), nil, ip("10.0.0.10"), nil), "isp_stub_maybe"},
		{"plain HTTP to the site's own page, no law", "example.com", l.env(ip("10.0.0.11"), nil, ip("10.0.0.11"), nil), "sni_blocked"},
		{"black hole", "example.com", l.env(ip("10.0.0.9"), nil, ip("10.0.0.9"), nil), "ip_unreachable"},
		{"refused", "example.com", l.env(ip("10.0.0.4"), nil, ip("10.0.0.4"), nil), "server_broken"},
		{"HTTP 502", "example.com", l.env(ip("10.0.0.5"), nil, ip("10.0.0.5"), nil), "server_broken"},
		{"no such site", "example.com", l.env(nil, notFound, nil, probe.ErrNXDomain), "no_such_site"},
		{"ISP DNS down", "example.com", l.env(nil, &net.DNSError{Err: "timeout", IsTimeout: true}, ip("10.0.0.1"), nil), "isp_dns_down"},
		{"wrong certificate name", "other.example.net", l.env(ip("10.0.0.1"), nil, ip("10.0.0.1"), nil), "bad_certificate"},
		{"TCP cut by name, HTTP/3 answers", "example.com", l.env(ip("10.0.0.13"), nil, ip("10.0.0.13"), nil), "tcp_cut_h3_ok"},
		{"the neutral name closed, HTTP/3 answers", "example.com", l.env(ip("10.0.0.14"), nil, ip("10.0.0.14"), nil), "tcp_cut_h3_ok"},
		{"TCP silent, HTTP/3 answers", "example.com", l.env(ip("10.0.0.15"), nil, ip("10.0.0.15"), nil), "tcp_cut_h3_ok"},
		{"TCP cut, QUIC cut too", "example.com", l.env(ip("10.0.0.16"), nil, ip("10.0.0.16"), nil), "sni_blocked"},
		{"TCP cut, QUIC shows another certificate", "example.com", l.env(ip("10.0.0.17"), nil, ip("10.0.0.17"), nil), "sni_blocked"},
		{"HTTPS works, offered HTTP/3 silent", "example.com", l.env(ip("10.0.0.18"), nil, ip("10.0.0.18"), nil), "http_reached"},
		{"fake-ip proxy path broken", "example.com", l.env(ip("198.18.0.5"), nil, ip("10.0.0.1"), nil), "proxy_path_broken"},
	}
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := probe.Run(context.Background(), c.env, c.site, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := rules.Match(rs, res.Facts()); got.ID != c.want {
				t.Errorf("verdict %s, want %s; facts %v", got.ID, c.want, res.Facts())
			}
		})
	}
}

// Different DNS answers can both serve the same site, as on the Steam store.
func TestDifferentDNSAnswers(t *testing.T) {
	good := serve(t, 200, "<title>ok</title>")
	pool := x509.NewCertPool()
	pool.AddCert(good.Certificate())
	l := &lab{pool: pool, routes: map[string]string{
		"10.0.0.1:443": good.Listener.Addr().String(),
		"10.0.0.2:443": good.Listener.Addr().String(),
		"10.0.0.3:443": "refused",
		"10.0.0.3:80":  "refused",
	}}
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, system, independent, status, verdict string
	}{
		{"both verified", "10.0.0.1", "10.0.0.2", "ok", "http_reached"},
		{"only independent verified", "10.0.0.3", "10.0.0.2", "warn", "dns_spoofed"},
		{"only system verified", "10.0.0.1", "10.0.0.3", "warn", "http_reached"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := l.env([]string{tc.system}, nil, []string{tc.independent}, nil)
			env.QUIC = nil
			var lastDNS string
			var sawTLS bool
			res, err := probe.Run(t.Context(), env, "example.com", func(s probe.Step) {
				if s.ID == "tls" {
					sawTLS = true
				}
				if s.ID == "dns" {
					lastDNS = s.Status
					if !sawTLS && lastDNS == "warn" {
						t.Error("warned before checking either certificate")
					}
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			f := res.Facts()
			dns := res.Steps[1]
			if dns.ID != "dns" || dns.Status != tc.status || lastDNS != dns.Status || f["dns.match"] != "differ" || f["dns.used"] != "system" ||
				f["tls.alt"] == "" || rules.Match(rs, f).ID != tc.verdict {
				t.Errorf("DNS %s (progress %s), verdict %s, facts %v", dns.Status, lastDNS, rules.Match(rs, f).ID, f)
			}
		})
	}
}

// A Cloudflare-fronted site that sees the person from another country: the way goes through a VPN.
func TestSeenFrom(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cf-Ray", "8f00000000000000-FRA")
		if r.URL.Path == "/cdn-cgi/trace" {
			fmt.Fprint(w, "fl=1\nip=203.0.113.9\nloc=DE\ncolo=FRA\n")
			return
		}
		fmt.Fprint(w, "<title>site</title>")
	}))
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	l := &lab{pool: pool, routes: map[string]string{"10.0.0.1:443": srv.Listener.Addr().String()}}
	env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
	env.Local = func(context.Context, string, probe.Markers) probe.Local {
		return probe.Local{Facts: map[string]string{"local.net": "ok", "local.country": "RU"}}
	}
	res, err := probe.Run(context.Background(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := res.Facts()
	if f["http.via_vpn"] != "true" || f["http.seen_country"] != "DE" || f["http.seen_colo"] != "FRA" {
		t.Errorf("facts %v", f)
	}
	if res.Mask["203.0.113.9"] == "" {
		t.Error("the address the site sees must be masked in the report")
	}
}

// A step that panics is recorded, and the check goes on.
func TestPanicIsContained(t *testing.T) {
	good := serve(t, 200, "ok")
	pool := x509.NewCertPool()
	pool.AddCert(good.Certificate())
	l := &lab{pool: pool, routes: map[string]string{"10.0.0.1:443": good.Listener.Addr().String()}}
	env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
	env.Local = func(context.Context, string, probe.Markers) probe.Local { panic("boom") }

	res, err := probe.Run(context.Background(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Steps[0].Status != "error" || res.Steps[0].Evidence["panic"] == nil {
		t.Errorf("local step = %+v, want status error with the panic in evidence", res.Steps[0])
	}
	if f := res.Facts(); f["http.status"] != "200" {
		t.Errorf("later steps did not run: %v", f)
	}
}
