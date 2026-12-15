package health

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"whynet/internal/probe"
)

// hostsLine is one active line of the hosts file.
type hostsLine struct {
	Text  string   // the line exactly as in the file (without the line break): the fix matches it
	Addr  string   // the address the names are sent to
	Names []string // lowercase
	Kind  string   // pin (a public address), block (0.0.0.0, loopback), local (LAN, link-local)
}

// ncsiNames are what Windows asks to decide "connected to the internet": blocking them makes the
// tray say "no internet" and some programs refuse to go online.
var ncsiNames = []string{"msftconnecttest.com", "msftncsi.com"}

// overlays are addresses that private networks use though they don't count as private: shared
// address space (Tailscale, a provider's NAT), Hamachi, Radmin VPN. No public site lives there.
var overlays = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("25.0.0.0/8"), netip.MustParsePrefix("26.0.0.0/8")}

func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(overlays, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// localZones never exist in public DNS: asking about them would only show a private name to outsiders.
var localZones = []string{".local", ".lan", ".home.arpa", ".internal", ".corp", ".home", ".localhost", ".test"}

func localName(n string) bool {
	n = strings.TrimSuffix(n, ".")
	return !strings.Contains(n, ".") || slices.ContainsFunc(localZones, func(z string) bool { return strings.HasSuffix(n, z) })
}

// parseHosts reads the active lines of a hosts file; comments, blanks and malformed lines are skipped.
func parseHosts(content string) []hostsLine {
	var out []hostsLine
	for _, raw := range strings.Split(strings.TrimPrefix(content, "\ufeff"), "\n") {
		raw = strings.TrimRight(raw, "\r")
		l, _, _ := strings.Cut(raw, "#")
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		ip, err := netip.ParseAddr(f[0])
		if err != nil {
			continue
		}
		h := hostsLine{Text: raw, Addr: ip.String(), Kind: "pin"}
		for _, n := range f[1:] {
			h.Names = append(h.Names, strings.ToLower(n))
		}
		switch {
		case ip.IsUnspecified() || ip.IsLoopback():
			h.Kind = "block"
		case !publicAddr(ip):
			h.Kind = "local"
		}
		out = append(out, h)
	}
	return out
}

// blocksNCSI reports whether a block line sends Windows' connectivity check names nowhere.
func blocksNCSI(lines []hostsLine) bool {
	for _, l := range lines {
		if l.Kind != "block" {
			continue
		}
		for _, n := range l.Names {
			for _, d := range ncsiNames {
				if n == d || strings.HasSuffix(n, "."+d) {
					return true
				}
			}
		}
	}
	return false
}

// failedResults: a refused address (dead), a different certificate name (other_cert) and two explicit
// TLS failures (no_tls). None proves a line stale by itself (a game server has no site): see judge.
// A timeout, cancellation or unknown result is unchecked.
var failedResults = []string{"dead", "other_cert", "no_tls"}

// pinCheck tests a pinned address: one TCP connect per address, then a TLS handshake per name.
type pinCheck struct {
	Dial  func(ctx context.Context, network, addr string) (net.Conn, error)
	DoH   func(ctx context.Context, host string) (probe.DoHAnswer, error)
	Roots *x509.CertPool // nil uses the system roots
	Wait  time.Duration  // per connect / handshake
	Cap   int            // names tested at most; the rest are "unchecked"
	Par   int            // at once
}

// pinResult is what pinCheck learned about one name.
type pinResult struct {
	Addr, Name, Result string
}

// run checks every unique pinned pair up to Cap and counts pairs without a conclusive check.
func (c pinCheck) run(ctx context.Context, lines []hostsLine) (res []pinResult, unchecked int) {
	type job struct{ addr, name string }
	var jobs []job
	seen := map[job]bool{}
	for _, l := range lines {
		if l.Kind != "pin" {
			continue
		}
		for _, n := range l.Names {
			j := job{l.Addr, n}
			if !seen[j] {
				seen[j] = true
				jobs = append(jobs, j)
			}
		}
	}
	if len(jobs) > c.Cap {
		unchecked, jobs = len(jobs)-c.Cap, jobs[:c.Cap]
	}
	// Check TCP once per address. A missing worker result leaves each of its names unchecked.
	connections := map[string]string{}
	var addrs []string
	for _, j := range jobs {
		if _, ok := connections[j.addr]; !ok {
			connections[j.addr] = ""
			addrs = append(addrs, j.addr)
		}
	}
	var mu sync.Mutex
	parallel(c.Par, len(addrs), func(i int) {
		status := c.connect(ctx, addrs[i])
		mu.Lock()
		connections[addrs[i]] = status
		mu.Unlock()
	})
	res = make([]pinResult, len(jobs))
	for i, j := range jobs {
		res[i] = pinResult{j.addr, j.name, "unchecked"}
	}
	parallel(c.Par, len(jobs), func(i int) {
		r := &res[i]
		switch connections[r.Addr] {
		case "dead":
			r.Result = "dead"
		case "ok":
			r.Result = c.handshake(ctx, r.Addr, r.Name)
		}
	})
	for _, r := range res {
		if r.Result == "unchecked" {
			unchecked++
		}
	}
	return res, unchecked
}

func (c pinCheck) connect(ctx context.Context, addr string) string {
	ctx, cancel := context.WithTimeout(ctx, c.Wait)
	defer cancel()
	if ctx.Err() != nil {
		return "unchecked"
	}
	conn, err := c.Dial(ctx, "tcp", net.JoinHostPort(addr, "443"))
	if conn != nil {
		defer conn.Close()
	}
	switch {
	case ctx.Err() != nil:
		return "unchecked"
	case err == nil && conn != nil:
		return "ok"
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.Errno(10061)): // WSAECONNREFUSED
		return "dead"
	default:
		return "unchecked"
	}
}

func (c pinCheck) handshake(ctx context.Context, addr, name string) string {
	err := c.tls(ctx, addr, &tls.Config{ServerName: name, RootCAs: c.Roots})
	var host x509.HostnameError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &host):
		return "other_cert"
	case errors.As(err, &unknown), errors.As(err, &invalid):
		return "untrusted"
	}
	if !pinTLSFailure(err) {
		return "unchecked"
	}
	// The handshake broke: with a neutral name too, or only with this one (cut by name: DPI)?
	control := c.tls(ctx, addr, &tls.Config{ServerName: "example.org", InsecureSkipVerify: true})
	if control == nil {
		return "cut"
	}
	if pinTLSFailure(control) {
		return "no_tls"
	}
	return "unchecked"
}

func pinTLSFailure(err error) bool {
	var ne net.Error
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	var header tls.RecordHeaderError
	var alert tls.AlertError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &header) || errors.As(err, &alert) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.Errno(10054)) // WSAECONNRESET
}

func (c pinCheck) tls(ctx context.Context, addr string, cfg *tls.Config) error {
	ctx, cancel := context.WithTimeout(ctx, c.Wait)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := c.Dial(ctx, "tcp", net.JoinHostPort(addr, "443"))
	if raw != nil {
		defer raw.Close()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	err = tls.Client(raw, cfg).HandshakeContext(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// failedLines are the pin lines whose every name failed the check; names with no result (unchecked) keep a line.
func failedLines(lines []hostsLine, res []pinResult) []hostsLine {
	got := map[[2]string]string{}
	for _, r := range res {
		got[[2]string{r.Addr, r.Name}] = r.Result
	}
	var out []hostsLine
	for _, l := range lines {
		if l.Kind != "pin" {
			continue
		}
		failed := true
		for _, n := range l.Names {
			if !slices.Contains(failedResults, got[[2]string{l.Addr, n}]) {
				failed = false
				break
			}
		}
		if failed {
			out = append(out, l)
		}
	}
	return out
}

// pinVerdict is judge's word on one failed line.
type pinVerdict struct {
	Why string // moved (stale), or what kept the line
	Now string // the working address of the line's first name
}

// judge decides which failed lines are stale (moved): another site answers at the pinned address, and
// public DNS gives every name on the line an address where HTTPS works with that name's own
// certificate. A refusal or a port without TLS is no evidence: a game server looks the same.
//
// shortcut: a private server that answers HTTPS with another name's certificate still looks moved;
// let the person untick a line when that is reported.
// shortcut: IPv4 only, like the DoH lookup; ask for AAAA when a stale IPv6 pin is seen.
func (c pinCheck) judge(ctx context.Context, failed []hostsLine, why map[[2]string]string) []pinVerdict {
	ctx, cancel := context.WithTimeout(ctx, pinJudgeWait)
	defer cancel()
	type public struct {
		ips      []string
		now, why string
	}
	out := make([]pinVerdict, len(failed))
	var names []string
	for i, l := range failed {
		switch {
		case slices.ContainsFunc(l.Names, func(n string) bool { return why[[2]string{l.Addr, n}] != "other_cert" }):
			out[i].Why = "no_site"
			continue
		case strings.Contains(l.Addr, ":"):
			out[i].Why = "ipv6"
			continue
		}
		for _, n := range l.Names {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	found := make([]public, len(names))
	parallel(c.Par, len(names), func(i int) {
		p := &found[i]
		if localName(names[i]) {
			p.why = "dns_unknown"
			return
		}
		a, err := c.DoH(ctx, names[i])
		switch {
		case errors.Is(err, probe.ErrNXDomain), err == nil && len(a.IPs) == 0:
			p.why = "dns_unknown"
			return
		case err != nil:
			p.why = "dns_unavailable"
			return
		}
		p.ips, p.why = a.IPs, "public_fails"
		for _, s := range a.IPs[:min(len(a.IPs), 2)] {
			ip, err := netip.ParseAddr(s)
			if err != nil || !publicAddr(ip) {
				continue
			}
			if c.tls(ctx, s, &tls.Config{ServerName: names[i], RootCAs: c.Roots}) == nil {
				p.now, p.why = s, "moved"
				return
			}
		}
	})
	for i, l := range failed {
		if out[i].Why != "" {
			continue
		}
		v := pinVerdict{Why: "moved"}
		for _, n := range l.Names {
			p := found[slices.Index(names, n)]
			if v.Now == "" {
				v.Now = p.now
			}
			switch {
			case slices.Contains(p.ips, l.Addr):
				v.Why = "same_address"
			case p.why == "": // the worker panicked
				v.Why = "dns_unavailable"
			case p.why != "moved":
				v.Why = p.why
			}
		}
		out[i] = v
	}
	return out
}

// parallel runs f(0..n-1), at most par at a time. A panic in one call is dropped (that item keeps
// its zero result): the area's own recover can't catch it in another goroutine, and it would end the app.
func parallel(par, n int, f func(int)) {
	sem := make(chan struct{}, max(par, 1))
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { recover(); <-sem; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}
