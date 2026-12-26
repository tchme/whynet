package health

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"whynet/internal/probe"
)

func TestHostsFixRequiresConfirmedPinFailures(t *testing.T) {
	const neighbor = "192.0.2.1 neighbor.example"
	const target = "192.0.2.2 target.example"
	const extra = "192.0.2.3 queued.example"
	const mixed = "192.0.2.2 target.example unchecked.example"
	secure := httptest.NewTLSServer(nil)
	defer secure.Close()
	roots := x509.NewCertPool()
	roots.AddCert(secure.Certificate())
	public := httptest.NewUnstartedServer(nil) // where public DNS sends every name
	public.TLS = &tls.Config{Certificates: []tls.Certificate{testCert(t, roots, "neighbor.example", "target.example", "queued.example", "unchecked.example")}}
	public.StartTLS()
	defer public.Close()
	openPipe := func(serve func(net.Conn)) net.Conn {
		client, server := net.Pipe()
		go func() { defer server.Close(); serve(server) }()
		return client
	}
	traits := new(net.Dialer)
	for _, tc := range []struct {
		name         string
		stage        int // 1 = connect, 2 = requested name TLS, 3 = control TLS
		cause        string
		content      string
		cap, unknown int
		fix          []string
	}{
		{"canceled before start", 0, "cancel", neighbor + "\n" + target, 10, 2, nil},
		{"canceled in TCP with queue", 1, "cancel", neighbor + "\n" + target + "\n" + extra, 10, 3, nil},
		{"canceled in requested TLS", 2, "cancel", neighbor + "\n" + target, 10, 1, nil},
		{"canceled in control TLS", 3, "cancel", neighbor + "\n" + target, 10, 1, nil},
		{"own timeout in TCP", 1, "deadline", neighbor + "\n" + target, 10, 1, []string{neighbor}},
		{"own timeout in requested TLS", 2, "deadline", neighbor + "\n" + target, 10, 1, []string{neighbor}},
		{"own timeout in control TLS", 3, "deadline", neighbor + "\n" + target, 10, 1, []string{neighbor}},
		{"socket timeout", 2, "timeout", neighbor + "\n" + target, 10, 1, []string{neighbor}},
		{"worker panic", 1, "panic", neighbor + "\n" + target + "\n" + mixed, 10, 2, []string{neighbor}},
		{"socket refusal", 1, "refused", neighbor + "\n" + target, 10, 0, []string{neighbor}},
		{"mismatched certificate", 2, "cert", neighbor + "\n" + target, 10, 0, []string{neighbor, target}},
		{"certificate and capped name on the same line", 2, "cert", neighbor + "\n" + mixed, 2, 1, []string{neighbor}},
		{"both TLS handshakes explicitly failed", 3, "protocol", neighbor + "\n" + target, 10, 0, []string{neighbor}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.stage == 0 {
				cancel()
			}
			dials := 0
			pc := pinCheck{Roots: roots, Wait: 300 * time.Millisecond, Cap: tc.cap, Par: 1}
			if tc.cause != "deadline" {
				pc.Wait = time.Second
			}
			pc.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
				switch addr {
				case "198.51.100.7:443":
					return traits.DialContext(ctx, network, public.Listener.Addr().String())
				case "192.0.2.1:443", "192.0.2.3:443": // another site's certificate
					return traits.DialContext(ctx, network, secure.Listener.Addr().String())
				}
				dials++
				if dials == tc.stage {
					switch tc.cause {
					case "cancel":
						cancel()
						return nil, syscall.Errno(10061)
					case "deadline":
						if tc.stage == 1 {
							<-ctx.Done()
							return nil, syscall.Errno(10061)
						}
						return openPipe(func(net.Conn) { <-ctx.Done() }), nil
					case "timeout":
						return nil, os.ErrDeadlineExceeded
					case "panic":
						panic("probe fixture")
					case "refused":
						return nil, syscall.Errno(10061)
					case "cert":
						return traits.DialContext(ctx, network, secure.Listener.Addr().String())
					}
				}
				if dials == 1 {
					return openPipe(func(net.Conn) {}), nil
				}
				return openPipe(func(server net.Conn) {
					buf := make([]byte, 64<<10)
					server.Read(buf)
					io.WriteString(server, "HTTP/1.0 200 OK\r\n\r\n")
				}), nil
			}
			pc.DoH = func(context.Context, string) (probe.DoHAnswer, error) {
				return probe.DoHAnswer{IPs: []string{"198.51.100.7"}}, nil
			}
			path := filepath.Join(t.TempDir(), "hosts")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			c := checker{ctx: ctx}
			s := probe.Step{ID: "health_hosts", Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
			c.readHosts(&s, path, pc)
			if tc.cause == "deadline" && ctx.Err() != nil {
				t.Fatal("test also exhausted the parent context")
			}
			if got := s.Facts["health.hosts_unchecked"]; got != strconv.Itoa(tc.unknown) {
				t.Errorf("unchecked = %s, want %d (evidence %v)", got, tc.unknown, s.Evidence["pin_results"])
			}
			if got := s.Evidence["pin_results"].(map[string]int)["unchecked"]; got != tc.unknown || (s.Status == "warn") != (tc.unknown > 0) {
				t.Errorf("unchecked evidence = %v, status %s, want %d", s.Evidence["pin_results"], s.Status, tc.unknown)
			}
			var fixed []string
			for _, a := range MakePlan(&Result{Steps: []probe.Step{s}}, []string{"hosts_stale"}).Actions {
				if a.ID == "hosts_comment" {
					fixed = a.Lines
				}
			}
			if !slices.Equal(fixed, tc.fix) || s.Facts["health.hosts_stale_found"] != strconv.FormatBool(len(tc.fix) > 0) {
				t.Errorf("hosts_comment = %q, want %q, evidence %v", fixed, tc.fix, s.Evidence)
			}
		})
	}
}

// testCert is a self-signed certificate for the names, trusted through roots.
func testCert(t *testing.T, roots *x509.CertPool, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: names, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	roots.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// pinLab is a few local TLS servers behind made-up addresses: 192.0.2.1 and 198.51.100.9 answer with
// another site's certificate, 198.51.100.7 is the working public site (a certificate for goodNames),
// 192.0.2.3 speaks no TLS, and everything else refuses the connection.
type pinLab struct {
	roots        *x509.CertPool
	other, good  string
	mu           sync.Mutex
	dialed       []string
	dialedByName map[string]int
}

func newPinLab(t *testing.T, goodNames ...string) *pinLab {
	t.Helper()
	l := &pinLab{roots: x509.NewCertPool()}
	for _, s := range []struct {
		addr  *string
		names []string
	}{{&l.other, []string{"other.example"}}, {&l.good, goodNames}} {
		srv := httptest.NewUnstartedServer(nil)
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{testCert(t, l.roots, s.names...)}}
		srv.StartTLS()
		t.Cleanup(srv.Close)
		*s.addr = srv.Listener.Addr().String()
	}
	return l
}

func (l *pinLab) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	l.mu.Lock()
	l.dialed = append(l.dialed, addr)
	l.mu.Unlock()
	var d net.Dialer
	switch addr {
	case "192.0.2.1:443", "198.51.100.9:443", "[2001:db8::1]:443":
		return d.DialContext(ctx, network, l.other)
	case "198.51.100.7:443":
		return d.DialContext(ctx, network, l.good)
	case "192.0.2.3:443":
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			buf := make([]byte, 64<<10)
			server.Read(buf)
			io.WriteString(server, "HTTP/1.0 200 OK\r\n\r\n")
		}()
		return client, nil
	}
	return nil, &net.OpError{Err: syscall.Errno(10061)}
}

func (l *pinLab) check(doh func(context.Context, string) (probe.DoHAnswer, error)) pinCheck {
	return pinCheck{Dial: l.dial, DoH: doh, Roots: l.roots, Wait: time.Second, Cap: 400, Par: 16}
}

// fixedLines runs the hosts step and returns what the fix would comment out.
func fixedLines(ctx context.Context, content string, pc pinCheck, t *testing.T) (fixed []string, s probe.Step) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s = probe.Step{ID: "health_hosts", Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
	(&checker{ctx: ctx}).readHosts(&s, path, pc)
	for _, a := range MakePlan(&Result{Steps: []probe.Step{s}}, []string{"hosts_stale"}).Actions {
		if a.ID == "hosts_comment" {
			fixed = a.Lines
		}
	}
	return fixed, s
}

func TestOnlyAnotherSitesPinIsStale(t *testing.T) {
	lab := newPinLab(t, "moved.example", "two.example")
	answer := func(ips ...string) func(context.Context, string) (probe.DoHAnswer, error) {
		return func(context.Context, string) (probe.DoHAnswer, error) { return probe.DoHAnswer{IPs: ips}, nil }
	}
	failed := func(err error) func(context.Context, string) (probe.DoHAnswer, error) {
		return func(context.Context, string) (probe.DoHAnswer, error) { return probe.DoHAnswer{}, err }
	}
	const moved = "192.0.2.1 moved.example"
	for _, tc := range []struct {
		name    string
		content string
		doh     func(context.Context, string) (probe.DoHAnswer, error)
		offered bool
		asked   bool // public DNS may be asked at all
		never   []string
	}{
		{"another certificate and a working public address", moved, answer("198.51.100.7"), true, true, nil},
		{"443 refused: a game server looks the same", "192.0.2.2 moved.example", answer("198.51.100.7"), false, false, nil},
		{"443 open without TLS", "192.0.2.3 moved.example", answer("198.51.100.7"), false, false, nil},
		{"public DNS does not know the name", moved, failed(probe.ErrNXDomain), false, true, nil},
		{"public DNS unreachable", moved, failed(errors.New("blocked")), false, true, nil},
		{"empty public answer", moved, answer(), false, true, nil},
		{"public DNS gives the same address", moved, answer("192.0.2.1"), false, true, nil},
		{"the public address refuses too", moved, answer("198.51.100.8"), false, true, nil},
		{"the public address shows another certificate", moved, answer("198.51.100.9"), false, true, nil},
		{"a loopback, private or overlay public answer is never dialled", moved, answer("127.0.0.1", "10.0.0.1", "26.0.0.1"), false, true,
			[]string{"127.0.0.1:443", "10.0.0.1:443", "26.0.0.1:443"}},
		{"an overlay answer first, a working one after", moved, answer("26.0.0.1", "198.51.100.7"), true, true, []string{"26.0.0.1:443"}},
		{"one of two names is unproven", "192.0.2.1 moved.example nx.example", func(_ context.Context, h string) (probe.DoHAnswer, error) {
			if h == "nx.example" {
				return probe.DoHAnswer{}, probe.ErrNXDomain
			}
			return probe.DoHAnswer{IPs: []string{"198.51.100.7"}}, nil
		}, false, true, nil},
		{"both names proven", "192.0.2.1 moved.example two.example", answer("198.51.100.7"), true, true, nil},
		{"an IPv6 pin", "2001:db8::1 moved.example", answer("198.51.100.7"), false, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab.mu.Lock()
			lab.dialed = nil
			lab.mu.Unlock()
			var asked atomic.Int32
			doh := func(ctx context.Context, h string) (probe.DoHAnswer, error) { asked.Add(1); return tc.doh(ctx, h) }
			fixed, s := fixedLines(context.Background(), tc.content, lab.check(doh), t)
			if tc.offered != (len(fixed) == 1 && fixed[0] == strings.Split(tc.content, "\n")[0]) || !tc.offered && len(fixed) != 0 {
				t.Errorf("offered %q, want offered=%t (facts %v, evidence %v)", fixed, tc.offered, s.Facts, s.Evidence)
			}
			if got := s.Facts["health.hosts_unsure"]; (got == "1") == tc.offered || got != "0" && got != "1" {
				t.Errorf("hosts_unsure = %s with offered=%t", got, tc.offered)
			}
			if asked.Load() > 0 && !tc.asked {
				t.Errorf("public DNS was asked %d times about a line that proves nothing", asked.Load())
			}
			if s.Status != "ok" || s.Facts["health.hosts_unchecked"] != "0" {
				t.Errorf("an unsure line must not turn the area yellow: %s %v", s.Status, s.Facts)
			}
			for _, bad := range tc.never {
				if slices.Contains(lab.dialed, bad) {
					t.Errorf("dialled %s: not a public address", bad)
				}
			}
		})
	}
}

// One address with 30 moved names, and a private server on another address that refuses 443: the fix
// takes exactly the 30, so a person never loses a line that nobody listed.
func TestRefusingServerIsNotInTheCommonFix(t *testing.T) {
	var names []string
	var content strings.Builder
	for i := range 30 {
		n := "m" + strconv.Itoa(i) + ".example"
		names = append(names, n)
		content.WriteString("192.0.2.1 " + n + "\r\n")
	}
	content.WriteString("203.0.113.9 login.game.example\r\n")
	lab := newPinLab(t, append(names, "login.game.example")...)
	var mu sync.Mutex
	var asked []string
	doh := func(_ context.Context, h string) (probe.DoHAnswer, error) {
		mu.Lock()
		asked = append(asked, h)
		mu.Unlock()
		return probe.DoHAnswer{IPs: []string{"198.51.100.7"}}, nil
	}
	// This tests line selection across 60 local TLS handshakes. Under -race a
	// batch can spend over a second waiting for the local server to run.
	pc := lab.check(doh)
	pc.Wait = 5 * time.Second
	fixed, s := fixedLines(context.Background(), content.String(), pc, t)
	if len(fixed) != 30 || slices.Contains(fixed, "203.0.113.9 login.game.example") {
		t.Fatalf("the fix has %d lines: %q", len(fixed), fixed)
	}
	if slices.Contains(asked, "login.game.example") || s.Facts["health.hosts_unsure"] != "1" || s.Facts["health.hosts_unsure_addrs"] != "203.0.113.9" {
		t.Errorf("the private server: asked %v, facts %v", asked, s.Facts)
	}
}

func TestPinJudgeLimits(t *testing.T) {
	lab := newPinLab(t, "moved.example")
	local := []string{"box.corp", "nas.lan", "printer.local", "router.home.arpa", "svc.internal", "x.home", "y.localhost", "z.test", "single"}
	var content strings.Builder
	for _, n := range local {
		content.WriteString("192.0.2.1 " + n + "\r\n")
	}
	var asked atomic.Int32
	doh := func(context.Context, string) (probe.DoHAnswer, error) {
		asked.Add(1)
		return probe.DoHAnswer{IPs: []string{"198.51.100.7"}}, nil
	}
	fixed, s := fixedLines(context.Background(), content.String(), lab.check(doh), t)
	if asked.Load() != 0 || len(fixed) != 0 || s.Facts["health.hosts_unsure"] != strconv.Itoa(len(local)) {
		t.Errorf("local names: asked %d, fixed %q, facts %v", asked.Load(), fixed, s.Facts)
	}
	raw, _ := json.Marshal(s.Evidence["unsure"])
	for _, n := range local {
		if strings.Contains(string(raw), n) {
			t.Errorf("the name %q is in the unsure evidence: %s", n, raw)
		}
	}
	for n, want := range map[string]bool{"a.lan.": true, "Printer": true, "my.corp": true, "example.com": false, "corp.example.com": false, "lan.example": false} {
		if localName(n) != want {
			t.Errorf("localName(%q) = %t", n, !want)
		}
	}

	// A lookup that never ends: the check returns with the parent's deadline and keeps the line.
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	hang := func(ctx context.Context, _ string) (probe.DoHAnswer, error) {
		<-ctx.Done()
		return probe.DoHAnswer{}, ctx.Err()
	}
	start := time.Now()
	fixed, s = fixedLines(ctx, "192.0.2.1 moved.example", lab.check(hang), t)
	if time.Since(start) > 5*time.Second || len(fixed) != 0 || s.Facts["health.hosts_unsure"] != "1" {
		t.Errorf("hanging DoH: %v, fixed %q, facts %v", time.Since(start), fixed, s.Facts)
	}

	// A lookup that panics: the line stays too, and the app lives.
	boom := func(context.Context, string) (probe.DoHAnswer, error) { panic("doh fixture") }
	fixed, s = fixedLines(context.Background(), "192.0.2.1 moved.example", lab.check(boom), t)
	if len(fixed) != 0 || s.Facts["health.hosts_unsure"] != "1" {
		t.Errorf("panicking DoH: fixed %q, facts %v", fixed, s.Facts)
	}
}

func TestUnreadableHostsIsAnError(t *testing.T) {
	c := checker{ctx: context.Background()}
	s := probe.Step{Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
	c.readHosts(&s, filepath.Join(t.TempDir(), "missing"), pinCheck{})
	if s.Status != "error" || s.Facts["health.hosts"] != "unreadable" || s.Evidence["error"] == nil {
		t.Errorf("unreadable hosts: %+v", s)
	}
}

// A zapret-pack style hosts file, as on the author's PC (2026-11-17), plus blocks and a LAN name.
const hostsSample = "# Copyright (c) Microsoft\r\n" +
	"127.0.0.1 localhost\r\n" +
	"149.154.167.220 telegram.me\r\n" +
	"149.154.167.220 telesco.pe   # pinned\r\n" +
	"104.25.158.178 a.example b.example\r\n" +
	"0.0.0.0 www.msftconnecttest.com\r\n" +
	"192.168.1.10 nas.lan\r\n" +
	"not-an-ip junk\r\n" +
	"   \r\n"

func TestParseHosts(t *testing.T) {
	lines := parseHosts(hostsSample)
	kinds := map[string]int{}
	for _, l := range lines {
		kinds[l.Kind]++
	}
	if len(lines) != 6 || kinds["pin"] != 3 || kinds["block"] != 2 || kinds["local"] != 1 {
		t.Fatalf("lines %d, kinds %v", len(lines), kinds)
	}
	if lines[2].Text != "149.154.167.220 telesco.pe   # pinned" {
		t.Errorf("the line must stay exactly as in the file: %q", lines[2].Text)
	}
	if !blocksNCSI(lines) {
		t.Error("a block of www.msftconnecttest.com breaks Windows' connectivity check")
	}
}

// Addresses of overlay networks are no public sites: a pin there is a private server, never checked or fixed.
func TestOverlayPinsAreLocal(t *testing.T) {
	for _, ip := range []string{"100.64.0.1", "100.127.255.1", "25.1.2.3", "26.1.2.3", "10.0.0.1", "169.254.1.1"} {
		if l := parseHosts(ip + " a.example"); len(l) != 1 || l[0].Kind != "local" {
			t.Errorf("%s: %+v", ip, l)
		}
	}
	for _, ip := range []string{"100.128.0.1", "100.63.0.1", "27.1.2.3", "24.1.2.3", "149.154.167.220", "2001:db8::1"} {
		if l := parseHosts(ip + " a.example"); len(l) != 1 || l[0].Kind != "pin" {
			t.Errorf("%s: %+v", ip, l)
		}
	}
}

func TestFailedLines(t *testing.T) {
	lines := parseHosts(hostsSample)
	res := []pinResult{
		{"149.154.167.220", "telegram.me", "dead"},
		{"149.154.167.220", "telesco.pe", "cut"}, // cut by name: DPI, the pin may be wanted
		{"104.25.158.178", "a.example", "other_cert"},
		{"104.25.158.178", "b.example", "no_tls"},
	}
	got := failedLines(lines, res)
	if len(got) != 2 || got[0].Names[0] != "telegram.me" || got[1].Addr != "104.25.158.178" {
		t.Fatalf("stale: %+v", got)
	}
	// A name left unchecked (over the cap) keeps its line.
	if got := failedLines(lines, res[:3]); len(got) != 1 {
		t.Errorf("a line with an unchecked name must stay: %+v", got)
	}
}

func TestHostsCommentRoundTrip(t *testing.T) {
	marker := "# [whynet test] "
	lines := []string{"149.154.167.220 telegram.me"}
	off, ok := prepareHostEdit([]byte(hostsSample), lines, marker, false)
	if !ok || !strings.Contains(string(off), "# [whynet test] 149.154.167.220 telegram.me\r\n") {
		t.Fatalf("comment: %t\n%s", ok, off)
	}
	if parseHosts(string(off))[1].Names[0] == "telegram.me" {
		t.Error("the commented line must not be active")
	}
	back, ok := prepareHostEdit(off, lines, marker, true)
	if !ok || string(back) != hostsSample {
		t.Errorf("round trip: %q", back)
	}
}

func TestProxyAddrs(t *testing.T) {
	for in, want := range map[string][]string{
		"127.0.0.1:10809":                          {"127.0.0.1:10809"},
		"http=127.0.0.1:8080;https=127.0.0.1:8080": {"127.0.0.1:8080"},
		"socks=10.0.0.1:1080":                      {"10.0.0.1:1080"},
		"http://proxy.lan":                         {"proxy.lan:80"},
		"http=alice:p=ss@proxy.test:8080;https=https://bob:p@ss@[::1]:8443": {"proxy.test:8080", "[::1]:8443"},
		"alice:p=ss@127.0.0.1:8080":                                         {"127.0.0.1:8080"},
		"alice:pass@":                                                       nil,
		"bad:99999":                                                         nil,
		"127.0.0.1:abcd":                                                    nil,
		"::1":                                                               {"[::1]:80"},
		"":                                                                  nil,
	} {
		if got := proxyAddrs(in); !slices.Equal(got, want) {
			t.Errorf("proxyAddrs(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseTCPGlobal(t *testing.T) {
	// Russian labels, English values: the author's Windows 11 (2026-11-17).
	ru := "Запрос активного состояния...\r\n\r\nГлобальные параметры TCP\r\n------\r\n" +
		"Состояние масштабирования на стороне приема          : enabled \r\n" +
		"Уровень автонастройки окна получения    : disabled \r\n" +
		"Мощность ECN                      : disabled \r\n"
	if rss, at := parseTCPGlobal(ru); rss != "enabled" || at != "disabled" {
		t.Errorf("ru: %s %s", rss, at)
	}
	if rss, at := parseTCPGlobal("garbage"); rss != "unknown" || at != "unknown" {
		t.Errorf("garbage: %s %s", rss, at)
	}
}

func TestForeignWinsock(t *testing.T) {
	got := foreignWinsock([]string{`%SystemRoot%\system32\mswsock.dll`, `%SystemRoot%\system32\rsvpsp.dll`,
		`C:\Program Files\Proxifier\PrxerNsp.dll`, `C:\Program Files\Proxifier\PrxerNsp.dll`})
	if !slices.Equal(got, []string{"prxernsp.dll"}) {
		t.Errorf("foreign: %v", got)
	}
}

func TestDNSVerdict(t *testing.T) {
	ok, dead, slow := dnsServer{Ms: 4}, dnsServer{Error: "timeout"}, dnsServer{Ms: 900}
	for want, servers := range map[string][]dnsServer{
		"none": nil, "ok": {ok, slow}, "dead_all": {dead, dead}, "dead_some": {ok, dead}, "slow": {slow},
	} {
		if got := dnsVerdict(servers); got != want {
			t.Errorf("%v: %s, want %s", servers, got, want)
		}
	}
}

func TestFirstOf(t *testing.T) {
	if f, m := firstOf([]string{"a", "b", "c", "d"}, 2); f != "a, b" || m != " (+2)" {
		t.Errorf("%q %q", f, m)
	}
	if f, m := firstOf([]string{"a"}, 2); f != "a" || m != "" {
		t.Errorf("%q %q", f, m)
	}
}

// fakeResult is a check that found a dead proxy, stale hosts lines and disabled autotuning.
func fakeResult() *Result {
	return &Result{Steps: []probe.Step{
		{ID: "health_proxy", Facts: map[string]string{"health.proxy": "dead"}},
		{ID: "health_hosts", Facts: map[string]string{"health.hosts_stale": "1"}, Evidence: map[string]any{"stale_lines": []string{"149.154.167.220 telegram.me"}}},
		{ID: "health_tcp", Facts: map[string]string{"health.autotuning": "disabled"}},
	}}
}

func TestMakePlan(t *testing.T) {
	p := MakePlan(fakeResult(), []string{"autotuning", "hosts_stale", "proxy_off"})
	var ids []string
	for _, a := range p.Actions {
		ids = append(ids, a.ID)
	}
	// Fixed order whatever the findings' order; ARP only because the batch needs admin anyway.
	if !slices.Equal(ids, []string{"proxy_enable", "hosts_comment", "tcp_global", "flush_dns", "flush_arp"}) {
		t.Fatalf("order: %v", ids)
	}
	if p.Undo[2] == nil || p.Undo[2].Value != "autotuninglevel=disabled" || p.Undo[3] != nil {
		t.Errorf("undo: %+v %+v", p.Undo[2], p.Undo[3])
	}
	// Proxy only: no admin, so no ARP flush and no prompt.
	if p := MakePlan(fakeResult(), []string{"proxy_off"}); len(p.Actions) != 2 || slices.ContainsFunc(p.Actions, Action.Admin) {
		t.Errorf("proxy only: %+v", p.Actions)
	}

}

func TestValidate(t *testing.T) {
	own := func(name string, index uint32) bool { return name == "Ethernet" || index == 7 }
	for _, a := range []Action{
		{ID: "proxy_enable", Value: "0"}, {ID: "tcp_global", Value: "autotuninglevel=normal"},
		{ID: "dns_source", Index: 7, Value: "dhcp"}, {ID: "dns_source", Index: 7, Value: "static", Values: []string{"1.1.1.1"}},
		{ID: "service_start", Value: "Dnscache"}, {ID: "hosts_comment", Lines: []string{"1.2.3.4 a.example"}},
		{ID: "dhcp_renew", Adapter: "Ethernet"}, {ID: "winhttp_set"}, {ID: "winhttp_set", Value: "10.0.0.1:3128", Values: []string{"<local>"}},
	} {
		if err := Validate(a, own); err != nil {
			t.Errorf("%+v: %v", a, err)
		}
	}
	for _, a := range []Action{
		{ID: "format_disk"}, {ID: "tcp_global", Value: "autotuninglevel=normal & del x"},
		{ID: "dns_source", Index: 99, Value: "dhcp"}, // not this PC's adapter (or a VPN one)
		{ID: "dns_source", Index: 7, Value: "static", Values: []string{"evil"}},
		{ID: "service_stop", Value: "Dnscache"}, {ID: "service_start", Value: "WinDefend"},
		{ID: "hosts_comment", Lines: []string{"a\nb"}}, {ID: "dhcp_renew", Adapter: "WireGuard"},
		{ID: "winhttp_set", Value: "x\" & calc"}, {ID: "pac_set", Value: "javascript:1"},
	} {
		if err := Validate(a, own); err == nil {
			t.Errorf("%+v must be refused", a)
		}
	}
}

func TestWorkingProxyWithLogin(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for _, prefix := range []string{"alice:pass@", "http=http://alice:pass@", "https=alice:p@ss@"} {
		addr := proxyAddrs(prefix + ln.Addr().String())
		if len(addr) != 1 || addr[0] != ln.Addr().String() {
			t.Errorf("wrong endpoint %v", addr)
			continue
		}
		if got := proxyState(t.Context(), addr); got != "ok" {
			t.Errorf("listening proxy reported %q", got)
		}
	}
}

func TestPACNeedsLocalEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local.pac")
	fileURL := "file:///" + filepath.ToSlash(path)
	if pacState(t.Context(), fileURL) != "dead" {
		t.Fatal("missing local file")
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if pacState(t.Context(), fileURL) != "ok" {
		t.Fatal("existing local file")
	}
	for _, raw := range []string{"file://files.invalid/no-fixture.pac", "file:relative.pac", "file:///bad%xx", "invalid://proxy.invalid/setting"} {
		if got := pacState(t.Context(), raw); got != "unknown" {
			t.Errorf("%s became %s", raw, got)
		}
	}
}
