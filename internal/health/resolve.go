package health

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"whynet/internal/probe"
)

// A failed sample alone never authorizes a repair. The full series can
// veto a DNS change when a server replied or the evidence is incomplete.
type NetAttempt struct {
	State string `json:"state"`
	MS    int64  `json:"ms"`
}

func outcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "unknown"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	var e net.Error
	if errors.As(err, &e) && e.Timeout() {
		return "timeout"
	}
	return "error"
}

var dnsQuestion = dnsmessage.Question{
	Name: dnsmessage.MustNewName("example.com."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET,
}

// Each sample sends exactly one question to this server. A resolver with
// automatic retries or hosts-file fallback can hide intermittent failures.
func lookupOnce(ctx context.Context, server string) string {
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(server, "53"))
	if err != nil {
		return outcome(err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if until, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(until); err != nil {
			return "unknown"
		}
	}
	var b [2]byte
	rand.Read(b[:])
	return queryOnce(conn, binary.BigEndian.Uint16(b[:]))
}

func queryOnce(conn net.Conn, id uint16) string {
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true}, Questions: []dnsmessage.Question{dnsQuestion}}
	wire, err := q.Pack()
	if err != nil {
		return "unknown"
	}
	if _, err := conn.Write(wire); err != nil {
		return outcome(err)
	}
	var buf [512]byte
	n, err := conn.Read(buf[:])
	if err != nil {
		return outcome(err)
	}
	var msg dnsmessage.Message
	if msg.Unpack(buf[:n]) != nil || !msg.Response || msg.ID != id || msg.OpCode != 0 || len(msg.Questions) != 1 {
		return "error"
	}
	matches := func(name dnsmessage.Name) bool { return strings.EqualFold(name.String(), dnsQuestion.Name.String()) }
	if question := msg.Questions[0]; question.Class != dnsQuestion.Class || question.Type != dnsQuestion.Type || !matches(question.Name) {
		return "error"
	}
	if msg.Truncated {
		return "truncated"
	}
	switch msg.RCode {
	case dnsmessage.RCodeNameError:
		return "empty"
	case dnsmessage.RCodeServerFailure:
		return "servfail"
	case dnsmessage.RCodeRefused:
		return "refused"
	case dnsmessage.RCodeSuccess:
	default:
		return "error"
	}
	for _, rr := range msg.Answers {
		if rr.Header.Class == dnsmessage.ClassINET && rr.Header.Type == dnsmessage.TypeA && matches(rr.Header.Name) {
			return "ok"
		}
	}
	return "empty"
}

const dnsRounds = 5
const dnsSeriesLimit = 4

func ipv4Resolver(address string) bool {
	ip, err := netip.ParseAddr(address)
	return err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsMulticast()
}

type DNSRun struct {
	Index    int          `json:"number"`
	Address  string       `json:"-"`
	Attempts []NetAttempt `json:"attempts"`
	Replies  int          `json:"replies"`
	Timeouts int          `json:"timeouts"`
	Worst    int64        `json:"slowest_reply_ms"`
}

// WithStats derives a consistent summary from the observed attempts without changing the saved evidence.
func (r DNSRun) WithStats() DNSRun {
	r.Replies, r.Timeouts, r.Worst = 0, 0, 0
	for _, a := range r.Attempts {
		switch a.State {
		case "ok":
			r.Replies++
			r.Worst = max(r.Worst, a.MS)
		case "timeout":
			r.Timeouts++
		}
	}
	return r
}

func dnsSeries(ctx context.Context, env networkEnv, ads []probe.Adapter, s *probe.Step) {
	var servers []string
	for _, ad := range ads {
		for _, server := range ad.DNS {
			ip, err := netip.ParseAddr(server)
			if err != nil || ip.IsUnspecified() || ip.IsMulticast() || strings.HasPrefix(strings.ToLower(server), "fec0:") {
				continue
			}
			v := ip.Unmap().String()
			if !slices.Contains(servers, v) {
				servers = append(servers, v)
			}
		}
	}
	total := len(servers)
	s.Facts["health.dns_series_servers"] = strconv.Itoa(total)
	if total == 0 {
		s.Status = "skip"
		return
	}
	if total > dnsSeriesLimit {
		servers = servers[:dnsSeriesLimit]
		s.Status = "warn"
	}
	rows := collect(ctx, len(servers), func(i int) DNSRun {
		d := DNSRun{Index: i + 1, Address: servers[i]}
		next := time.Now()
		for range dnsRounds {
			if !waitFor(ctx, next) {
				break
			}
			at := time.Now()
			next = at.Add(2 * env.interval)
			part, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
			state := env.dns(part, servers[i])
			if part.Err() != nil {
				state = outcome(part.Err())
			}
			cancel()
			if ctx.Err() != nil {
				break
			}
			ms := max(1, time.Since(at).Milliseconds())
			d.Attempts = append(d.Attempts, NetAttempt{state, ms})
		}
		return d.WithStats()
	})
	var ok, attempts, unstable, timeouts, silent int
	for _, r := range rows {
		ok += r.Replies
		timeouts += r.Timeouts
		attempts += len(r.Attempts)
		if len(r.Attempts) < dnsRounds || slices.ContainsFunc(r.Attempts, func(x NetAttempt) bool { return x.State == "unknown" || x.State == "" }) {
			s.Status = "warn"
			continue
		}
		if r.Replies > 0 && r.Replies < len(r.Attempts) {
			unstable++
		}
		if r.Replies == 0 {
			silent++
			s.Status = "warn"
		}
	}
	s.Evidence["resolvers"] = rows
	s.Facts["health.dns_series_ok"] = strconv.Itoa(ok)
	s.Facts["health.dns_series_requests"] = strconv.Itoa(attempts)
	s.Facts["health.dns_series_timeouts"] = strconv.Itoa(timeouts)
	s.Facts["health.dns_series_mixed"] = strconv.Itoa(unstable)
	s.Facts["health.dns_series_silent"] = strconv.Itoa(silent)
	s.Facts["health.dns_intermittent"] = strconv.FormatBool(unstable > 0)
}

// Compare the same service and port per pair, independently of DNS,
// HTTP policy, redirects and automatic fallback between IP families.
var endpoints = [...]struct{ v4, v6 string }{
	{"1.1.1.1", "2606:4700:4700::1111"},
	{"8.8.8.8", "2001:4860:4860::8888"},
	{"9.9.9.9", "2620:fe::fe"},
}

type FamilyPair struct {
	IPv4 string     `json:"ipv4"`
	IPv6 string     `json:"ipv6"`
	Four NetAttempt `json:"tcp4"`
	Six  NetAttempt `json:"tcp6"`
}
type Families struct {
	Rows    []FamilyPair `json:"pairs"`
	Has4    bool         `json:"has_ipv4"`
	Has6    bool         `json:"has_global_ipv6"`
	OK4     int          `json:"ok_ipv4"`
	OK6     int          `json:"ok_ipv6"`
	Partial bool         `json:"partial,omitempty"`
}

func connectOnce(ctx context.Context, network, host string) string {
	conn, err := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(host, "443"))
	if conn != nil {
		conn.Close()
	}
	return outcome(err)
}

func compareFamilies(ctx context.Context, env networkEnv, ads []probe.Adapter) *Families {
	v := &Families{}
	for _, a := range ads {
		v.Has6 = v.Has6 || a.IPv6Global
		v.Has4 = v.Has4 || slices.ContainsFunc(a.IPv4, func(address string) bool {
			ip, err := netip.ParseAddr(address)
			return err == nil && ip.Is4() && ip.IsGlobalUnicast()
		})
	}
	res := collect(ctx, 2*len(endpoints), func(i int) NetAttempt {
		e := endpoints[i/2]
		enabled, network, host := v.Has4, "tcp4", e.v4
		if i%2 == 1 {
			enabled, network, host = v.Has6, "tcp6", e.v6
		}
		if !enabled {
			return NetAttempt{State: "absent"}
		}
		part, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		start := time.Now()
		state := env.connect(part, network, host)
		if part.Err() != nil {
			state = outcome(part.Err())
		}
		return NetAttempt{State: state, MS: max(1, time.Since(start).Milliseconds())}
	})
	for i, e := range endpoints {
		four, six := res[i*2], res[i*2+1]
		if four.State == "ok" {
			v.OK4++
		}
		if six.State == "ok" {
			v.OK6++
		}
		if four.State == "" || six.State == "" || four.State == "unknown" || six.State == "unknown" {
			v.Partial = true
		}
		v.Rows = append(v.Rows, FamilyPair{e.v4, e.v6, four, six})
	}
	return v
}

// Preserve the existing IPv6 fact but require successful IPv4 controls
// and multiple completed comparisons before reporting IPv6-only failure.
func (v *Families) ipv6Step(s *probe.Step, adapterErr error) {
	switch {
	case adapterErr != nil:
		s.Status = "error"
	case !v.Has6:
		s.Facts["health.ipv6"] = "none"
	case v.OK6 > 0:
		s.Facts["health.ipv6"] = "ok"
	case !v.Partial && v.OK4 >= 2:
		s.Facts["health.ipv6"] = "broken"
	default:
		s.Status = "warn"
	}
}

func (v *Families) step(s *probe.Step, adapterErr error) {
	if adapterErr != nil {
		s.Status = "error"
		return
	}
	s.Evidence["comparisons"] = v
	f := s.Facts
	f["health.tcp_pairs"] = strconv.Itoa(len(v.Rows))
	if v.Has4 {
		f["health.tcp4_ok"] = strconv.Itoa(v.OK4)
	}
	if v.Has6 {
		f["health.tcp6_ok"] = strconv.Itoa(v.OK6)
	}
	if v.Partial || v.OK4+v.OK6 == 0 {
		s.Status = "warn"
	}
	f["health.tcp4_only_failed"] = strconv.FormatBool(!v.Partial && v.Has4 && v.OK4 == 0 && v.OK6 >= 2)
	f["health.tcp_partial"] = strconv.FormatBool(!v.Partial && (v.OK4 > 0 && v.OK4 < len(v.Rows) || v.OK6 > 0 && v.OK6 < len(v.Rows)))
	if v.Has4 && v.OK4 == 0 && v.OK6 < 2 {
		s.Status = "warn"
	}
	if v.Has6 && v.OK6 == 0 && v.OK4 < 2 {
		s.Status = "warn"
	}
}
