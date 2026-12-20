package inspect

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"whynet/internal/domain"
	"whynet/internal/probe"
)

type Attempt struct {
	Number  int    `json:"number"`
	IP      string `json:"ip,omitempty"`
	Stage   string `json:"stage"`
	Timeout bool   `json:"timeout,omitempty"`
	Status  int    `json:"status,omitempty"`
	TotalMs int64  `json:"total_ms"`
	DNSMs   int64  `json:"dns_ms,omitempty"`
	TCPMs   int64  `json:"tcp_ms,omitempty"`
	TLSMs   int64  `json:"tls_ms,omitempty"`
	HTTPMs  int64  `json:"http_ms,omitempty"`
}
type Series struct {
	Host      string    `json:"host"`
	Requested int       `json:"requested"`
	Attempts  []Attempt `json:"attempts"`
	Success   int       `json:"success"`
	Timeouts  int       `json:"timeouts"`
	MedianMs  int64     `json:"median_success_ms"`
	WorstMs   int64     `json:"worst_ms"`
}

var syntheticRange = netip.MustParsePrefix("198.18.0.0/15")
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.2.0/24"), syntheticRange,
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// A pasted page supplies only a host. Never repeat a path, query, credentials,
// redirect target or nonstandard port. HEAD is always sent to HTTPS /.
func ServerHost(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 2048 {
		return ""
	}
	if ip, err := netip.ParseAddr(s); err == nil {
		if publicIP(ip) {
			return ip.Unmap().String()
		}
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if publicIP(ip) {
			return ip.Unmap().String()
		}
		return ""
	}
	host, _, err := probe.Target(s)
	if err != nil || !domain.Site(host) {
		return ""
	}
	return host
}

type serverTest struct {
	lookup          func(context.Context, string) ([]netip.Addr, error)
	dial            func(context.Context, string, string) (net.Conn, error)
	roots           *x509.CertPool
	limit, interval time.Duration
}

func defaultServer() serverTest {
	return serverTest{
		lookup: func(ctx context.Context, h string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", h)
		},
		dial: (&net.Dialer{}).DialContext, limit: 4 * time.Second, interval: time.Second,
	}
}
func measured(start time.Time) int64 { return max(1, time.Since(start).Milliseconds()) }

func (s serverTest) attempt(parent context.Context, host string, number int, uses map[netip.Addr]int) (a Attempt) {
	return s.request(parent, host, number, uses, nil)
}

// Only the built-in Windows health samples supply an asset. All user-entered
// targets still use HEAD / and never carry a path from the input.
func (s serverTest) request(parent context.Context, host string, number int, uses map[netip.Addr]int, asset *cdnAsset) (a Attempt) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, s.limit)
	defer cancel()
	a.Number = number
	var err error
	defer func() {
		if recover() != nil {
			a.Stage = "unknown"
		}
		var e net.Error
		a.Timeout = a.Stage != "ok" && (errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &e) && e.Timeout())
		a.TotalMs = measured(start)
	}()
	a.Stage = "dns"
	var ips []netip.Addr
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = s.lookup(ctx, host)
		a.DNSMs = measured(start)
		if err != nil || len(ips) == 0 || ctx.Err() != nil {
			return
		}
	}
	// Exercise returned addresses evenly while following current DNS answers.
	var ip, first netip.Addr
	// A CDN sample has one retry. Prefer the other family if the new
	// DNS response still offers it. Ordinary series keep rotating evenly.
	if asset != nil && number == 2 {
		for previous := range uses {
			first = previous
			break
		}
	}
	standins := 0
	for _, candidate := range ips {
		candidate = candidate.Unmap()
		if syntheticRange.Contains(candidate) {
			standins++
		}
		if !publicIP(candidate) {
			continue
		}
		if first.IsValid() && first.Is4() != candidate.Is4() {
			ip = candidate
			break
		}
		if !ip.IsValid() || uses[candidate] < uses[ip] {
			ip = candidate
		}
	}
	if !ip.IsValid() {
		a.Stage = "unavailable"
		if asset != nil && standins > 0 && standins == len(ips) {
			a.Stage = "standin"
		}
		return
	}
	a.IP = ip.String()
	uses[ip]++
	a.Stage = "tcp"
	stage := time.Now()
	conn, err := s.dial(ctx, "tcp", net.JoinHostPort(a.IP, "443"))
	a.TCPMs = measured(stage)
	if err != nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if end, ok := ctx.Deadline(); ok {
		if err = conn.SetDeadline(end); err != nil {
			return
		}
	}
	a.Stage = "tls"
	stage = time.Now()
	c := tls.Client(conn, &tls.Config{ServerName: host, RootCAs: s.roots, NextProtos: []string{"http/1.1"}})
	err = c.HandshakeContext(ctx)
	a.TLSMs = measured(stage)
	if err != nil {
		return
	}
	a.Stage = "http"
	stage = time.Now()
	defer func() { a.HTTPMs = measured(stage) }()
	name := host
	if strings.Contains(name, ":") {
		name = "[" + name + "]"
	}
	method, path := http.MethodHead, "/"
	if asset != nil {
		method, path = http.MethodGet, asset.path
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+name+path, nil)
	if err != nil {
		return
	}
	req.Close = true
	req.Header.Set("User-Agent", "WhyNet")
	if asset != nil {
		req.Header.Set("Range", "bytes=0-511")
		req.Header.Set("Accept-Encoding", "identity")
	}
	if err = req.Write(c); err != nil {
		return
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 16<<10)), req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	a.Status = resp.StatusCode
	if asset != nil {
		a.Stage, err = asset.check(resp)
		return
	}
	if a.Status >= 200 && a.Status < 400 {
		a.Stage = "ok"
	}
	return
}

func (s serverTest) run(ctx context.Context, host string, n int, progress func(Progress)) *Series {
	r := &Series{Host: host, Requested: n, MedianMs: -1}
	uses := map[netip.Addr]int{}
	var ok []int64
	for i := 1; i <= n; i++ {
		if ctx.Err() != nil {
			return nil
		}
		// Native DNS and certificate APIs can outlive a context deadline.
		// Allow cancellation to drain, then stop the series entirely if the
		// worker is still blocked. Only that worker owns the address counts.
		start := time.Now()
		result := make(chan Attempt, 1)
		go func() { result <- s.attempt(ctx, host, i, uses) }()
		var a Attempt
		select {
		case <-ctx.Done():
			return nil
		case a = <-result:
		case <-time.After(s.limit + 250*time.Millisecond):
			a = Attempt{Number: i, Stage: "unknown", Timeout: true, TotalMs: measured(start)}
		}
		if ctx.Err() != nil {
			return nil
		}
		if a.Stage == "ok" {
			ok = append(ok, a.TotalMs)
			r.Success++
		}
		if a.Timeout {
			r.Timeouts++
		}
		r.WorstMs = max(a.TotalMs, r.WorstMs)
		r.Attempts = append(r.Attempts, a)
		if progress != nil {
			progress(Progress{Attempt: &a})
		}
		// Respect throttling without retries or redirects.
		if a.Status == 429 || a.Status == 405 || a.Status == 501 || a.Stage == "unavailable" || a.Stage == "unknown" {
			break
		}
		if i < n {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(s.interval):
			}
		}
	}
	if len(ok) > 0 {
		slices.Sort(ok)
		r.MedianMs = (ok[(len(ok)-1)/2] + ok[len(ok)/2]) / 2
	}
	return r
}

func (r *Series) facts() map[string]string {
	f := map[string]string{}
	if len(r.Attempts) < r.Requested || slices.ContainsFunc(r.Attempts, func(x Attempt) bool { return x.Stage == "unknown" || x.Stage == "unavailable" }) {
		f["series.partial"] = "true"
	}
	if r.Success > 0 {
		f["series.answered"] = "true"
	}
	if r.Success < len(r.Attempts) {
		f["series.errors"] = "true"
	}
	if r.Timeouts > 0 {
		f["series.timeout"] = "true"
	}
	// Compare only repeated observations on addresses contacted directly.
	type totals struct{ ok, failed int }
	counts := map[string]totals{}
	for _, a := range r.Attempts {
		if a.Status == 429 {
			f["series.limited"] = "true"
		}
		if a.Status == 405 || a.Status == 501 {
			f["series.head"] = "true"
		}
		if a.IP == "" {
			continue
		}
		t := counts[a.IP]
		if a.Stage == "ok" {
			t.ok++
		} else if a.Status == 0 {
			t.failed++
		}
		counts[a.IP] = t
	}
	var steady, failed bool
	for _, t := range counts {
		steady = steady || t.ok >= 2 && t.failed == 0
		failed = failed || t.failed >= 2 && t.ok == 0
	}
	if steady && failed {
		f["series.split"] = "true"
	}
	return f
}
