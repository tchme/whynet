// Package health checks this PC's network setup (docs/health.md): every area records facts and
// raw evidence; rules/health.yaml decides what is wrong; fix.go changes what the person agreed to.
package health

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

// Areas in the order the screen and the report list them.
var Areas = append([]string{"health_adapter", "health_address", "health_dns", "health_proxy", "health_hosts",
	"health_tcp", "health_ipv6", "health_mtu", "health_clock", "health_soft"}, NetworkAreas...)

// Result is one health check.
type Result struct {
	Comparison       *Comparison `json:"reference,omitempty"`
	ReferenceError   bool        `json:"-"`
	current          *reference
	referenceVersion string
	Started          time.Time         `json:"started"`
	Seconds          float64           `json:"seconds"`
	Steps            []probe.Step      `json:"steps"`
	Mask             map[string]string `json:"-"`
	ActiveHostLines  map[string]bool   `json:"-"` // exact active lines, for checking an applied hosts comment
	adapters         []probe.Adapter
}

// Facts merges every area's facts.
func (r *Result) Facts() map[string]string {
	f := map[string]string{}
	for _, s := range r.Steps {
		maps.Copy(f, s.Facts)
	}
	return f
}

// Evidence is one area's evidence value, nil when missing.
func (r *Result) Evidence(area, key string) any {
	for _, s := range r.Steps {
		if s.ID == area {
			return s.Evidence[key]
		}
	}
	return nil
}

// Thresholds (docs/health.md, "Calls made by the designer").
const (
	errorWindow  = 8 * time.Second // the adapter's error counters: read at the start and this long after
	errorsGrown  = 10              // new errors in that window that make a finding
	slowLinkMbps = 100             // a wired link at this speed or less
	weakWiFiPct  = 40
	dnsSlow      = 500 * time.Millisecond
	dnsQueryWait = 1500 * time.Millisecond
	pinCap       = 400              // hosts names tested at most
	pinJudgeWait = 10 * time.Second // asking public DNS about the failed ones, all together
)

type checker struct {
	ctx          context.Context
	m            probe.Markers
	start        time.Time
	local        func() probe.Local
	adapters     []probe.Adapter // up, read once at the start
	adErr        error
	active       pathInfo // shared by settings, measurements and the saved reference
	errorsBefore *uint64
	hostLines    map[string]bool
}

// Options are per check. Never request elevation on an automatic recheck.
type Options struct{ Traffic bool }

func RunWith(ctx context.Context, m probe.Markers, opt Options, onStep func(probe.Step)) *Result {
	var meter backgroundMeter
	if opt.Traffic && ctx.Err() == nil {
		meter = startMeter(ctx, openMeter)
		// If cancellation prevents the traffic worker from starting, the
		// caller still owns the helper. Meter.Close is idempotent.
		defer meter.Close()
	}
	c := &checker{ctx: ctx, m: m, start: time.Now()}
	localCh := make(chan probe.Local, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				localCh <- probe.Local{Facts: map[string]string{}, Evidence: map[string]any{"panic": fmt.Sprint(p)}, Mask: map[string]string{}}
			}
		}()
		localCh <- probe.LocalInfo(ctx, m)
	}()
	c.local = sync.OnceValue(func() probe.Local { return <-localCh })
	c.adapters, c.adErr = probe.Adapters()
	env := networkDefaults()
	c.active = c.path(env)
	if a := c.active.adapter; a != nil {
		if n, ok := errorCount(a.LUID); ok {
			c.errorsBefore = &n
		}
	}

	// The DNS probes run in parallel. Publish the repair decision only once
	// both have finished, including when a series failed or timed out.
	dnsRuns := make(chan []DNSRun, 1)
	areas := map[string]func(*probe.Step){
		"health_dns":     func(s *probe.Step) { c.dns(s, dnsRuns) },
		"health_adapter": c.adapter, "health_address": c.address, "health_proxy": c.proxy,
		"health_hosts": c.hosts, "health_tcp": c.tcp, "health_mtu": c.mtu,
		"health_clock": c.clock, "health_soft": c.soft,
	}
	maps.Copy(areas, c.networkChecks(env, meter))
	var mu sync.Mutex
	done := map[string]probe.Step{}
	var wg sync.WaitGroup
	for _, id := range Areas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := probe.Step{ID: id, Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
			t0 := time.Now()
			func() {
				defer func() {
					if p := recover(); p != nil {
						s.Status = "error"
						s.Evidence["panic"] = fmt.Sprint(p)
					}
				}()
				areas[id](&s)
			}()
			if id == "health_dns_series" {
				runs, _ := s.Evidence["resolvers"].([]DNSRun)
				dnsRuns <- runs
			}
			s.Ms = time.Since(t0).Milliseconds()
			mu.Lock()
			defer mu.Unlock()
			done[id] = s
			if onStep != nil {
				onStep(s)
			}
		}()
	}
	wg.Wait()
	res := &Result{Started: c.start, Mask: map[string]string{}, ActiveHostLines: c.hostLines, adapters: c.physical()}
	for _, id := range Areas {
		res.Steps = append(res.Steps, done[id])
	}
	maps.Copy(res.Mask, c.local().Mask)
	res.current = c.captureReference(res, routing(ctx))
	res.Seconds = time.Since(c.start).Seconds()
	return res
}

// physical are the adapters that are up and are neither a VPN nor a virtual machine's switch.
func (c *checker) physical() []probe.Adapter {
	var out []probe.Adapter
	for _, a := range c.adapters {
		if !c.m.IsVPN(a) && !c.virtual(a) {
			out = append(out, a)
		}
	}
	return out
}

func (c *checker) virtual(a probe.Adapter) bool {
	s := strings.ToLower(a.Name + " " + a.Description)
	return slices.ContainsFunc(c.m.VirtualAdapters, func(v string) bool { return strings.Contains(s, v) })
}

// view is an adapter as the report lists it: no addresses, they are private.
func (c *checker) view(a probe.Adapter) map[string]any {
	return map[string]any{"name": a.Name, "description": a.Description, "kind": a.Kind, "link_mbps": a.Mbps,
		"mtu": a.MTU, "dhcp": a.DHCP, "vpn": c.m.IsVPN(a), "virtual": c.virtual(a), "gateway": len(a.Gateways) > 0}
}

func (c *checker) adapter(s *probe.Step) {
	if c.adErr != nil {
		s.Status = "error"
		s.Evidence["error"] = c.adErr.Error()
		return
	}
	var all []map[string]any
	for _, a := range c.adapters {
		all = append(all, c.view(a))
	}
	s.Evidence["adapters"] = all
	m := c.active.adapter
	if m == nil {
		s.Facts["health.adapter"] = "none"
		return
	}
	s.Facts["health.adapter"] = m.Kind
	s.Facts["health.adapter_fallback"] = strconv.FormatBool(c.active.fallback)
	s.Facts["health.link_mbps"] = strconv.FormatUint(m.Mbps, 10)
	s.Facts["health.link_slow"] = strconv.FormatBool(m.Kind == "cable" && m.Mbps > 0 && m.Mbps <= slowLinkMbps)
	if m.Kind == "wifi" {
		if w, ok, err := live.ReadWiFi(m.GUID); err != nil {
			s.Status = "error"
			s.Evidence["wifi_error"] = err.Error()
		} else if ok {
			s.Facts["health.wifi_signal"] = strconv.Itoa(w.Signal)
			s.Facts["health.wifi_band"] = w.Band
			s.Facts["health.wifi_weak"] = strconv.FormatBool(w.Signal < weakWiFiPct)
			w.SSID = "" // can name a person; not needed here
			s.Evidence["wifi"] = w
		}
	}
	// New errors while the check runs: old ones may be from a cable plugged in weeks ago.
	select {
	case <-time.After(time.Until(c.start.Add(errorWindow))):
	case <-c.ctx.Done():
		s.Status = "skip"
		return
	}
	if c.errorsBefore != nil {
		if n, ok := errorCount(m.LUID); ok {
			adapterErrors(s, *c.errorsBefore, n)
		}
	}
}

func adapterErrors(s *probe.Step, before, after uint64) {
	s.Evidence["errors_total"] = after
	if after < before {
		// A reset or reconnect invalidated this interval.
		if s.Status == "ok" {
			s.Status = "warn"
		}
		s.Facts["health.errors_reset"] = "true"
		return
	}
	delta := after - before
	s.Facts["health.errors_new"] = strconv.FormatUint(delta, 10)
	s.Facts["health.errors_growing"] = strconv.FormatBool(delta >= errorsGrown)
}

func (c *checker) address(s *probe.Step) {
	if c.adErr != nil {
		s.Status = "error"
		s.Evidence["adapter_error"] = c.adErr.Error()
		return
	}
	m := c.active.adapter
	s.Facts["health.gateway"] = "none"
	if m != nil && len(m.Gateways) > 0 {
		s.Facts["health.gateway"] = "ok"
	}
	// 169.254.x.x and nothing else: the adapter asked the router for an address and got no answer.
	for _, a := range c.physical() {
		apipa := len(a.IPv4) > 0
		for _, ip := range a.IPv4 {
			apipa = apipa && strings.HasPrefix(ip, "169.254.")
		}
		if apipa && a.DHCP {
			s.Facts["health.apipa"] = "true"
			s.Facts["health.apipa_adapter"] = a.Name
			s.Evidence["apipa"] = map[string]any{"name": a.Name, "luid": a.LUID}
			break
		}
	}
	if s.Facts["health.apipa"] == "" {
		s.Facts["health.apipa"] = "false"
	}
	s.Facts["health.connectivity"] = connectivity()
	if s.Facts["health.connectivity"] == "unknown" {
		s.Status = "error"
	}
	var vpn []string
	for _, a := range c.adapters {
		if c.m.IsVPN(a) {
			vpn = append(vpn, a.Name)
		}
	}
	s.Facts["health.vpn_adapters"] = strconv.Itoa(len(vpn))
	if len(vpn) > 0 {
		s.Evidence["vpn_adapters"] = vpn
	}
	l := c.local()
	for _, k := range []string{"local.net", "local.vpn", "local.country"} {
		if v, ok := l.Facts[k]; ok {
			s.Facts[k] = v
		}
	}
	for _, k := range []string{"os", "public"} {
		if v, ok := l.Evidence[k]; ok {
			s.Evidence[k] = v
		}
	}
	// Windows says "no internet" while whynet reached Cloudflare: something local fools its check.
	_, reached := l.Evidence["public"]
	s.Facts["health.ncsi_wrong"] = strconv.FormatBool(reached && s.Facts["health.connectivity"] != "internet" && s.Facts["health.connectivity"] != "unknown")
}

// dnsServer is one DNS server an adapter uses, and how it answered.
type dnsServer struct {
	Adapter   string `json:"adapter"`
	Server    string `json:"server"`
	Manual    bool   `json:"manual"`
	Ms        int64  `json:"ms,omitempty"`
	Error     string `json:"error,omitempty"`
	index     uint32
	automatic bool
}

type dnsFix struct {
	Adapter string   `json:"adapter"`
	Index   uint32   `json:"index"`
	LUID    uint64   `json:"luid"`
	Manual  []string `json:"manual"`
	DHCP    []string `json:"dhcp"`
}

func (c *checker) dns(s *probe.Step, samples <-chan []DNSRun) {
	s.Facts["health.dnscache"] = probe.ServiceState("Dnscache")
	if s.Facts["health.dnscache"] == "unknown" || c.adErr != nil {
		s.Status = "error"
	}
	var servers []dnsServer
	var fixes []dnsFix
	for _, a := range c.physical() {
		manual, dhcp := dnsConfig(a.GUID)
		for _, ip := range a.DNS {
			if strings.HasPrefix(ip, "fec0:") {
				continue // the old site-local placeholder Windows lists when there is no IPv6 DNS
			}
			servers = append(servers, dnsServer{Adapter: a.Name, Server: ip, Manual: slices.Contains(manual, ip),
				index: a.Index, automatic: slices.Contains(dhcp, ip)})
		}
		// Servers set by hand that don't answer, while the router's (from DHCP) would: back to automatic.
		if len(manual) > 0 && len(dhcp) > 0 && a.DHCP {
			fixes = append(fixes, dnsFix{a.Name, a.Index, a.LUID, manual, dhcp})
		}
	}
	parallel(8, len(servers), func(i int) {
		d, err := queryDNS(c.ctx, servers[i].Server)
		if err != nil {
			servers[i].Error = err.Error()
		} else {
			servers[i].Ms = max(d.Milliseconds(), 1)
		}
	})
	finishDNS(s, servers, fixes, <-samples, func(ip string) bool {
		return dhcpAnswers(c.ctx, ip, lookupOnce)
	})
}

// Negative replies prove the configured server is alive. A replacement must resolve the control name.
func dhcpAnswers(ctx context.Context, ip string, lookup func(context.Context, string) string) bool {
	qctx, cancel := context.WithTimeout(ctx, dnsQueryWait)
	defer cancel()
	return qctx.Err() == nil && lookup(qctx, ip) == "ok" && qctx.Err() == nil
}

func finishDNS(s *probe.Step, servers []dnsServer, fixes []dnsFix, runs []DNSRun, answers func(string) bool) {
	s.Evidence["servers"] = servers
	s.Facts["health.dns"] = dnsVerdict(servers)
	s.Facts["health.dns_manual_dead"] = "false"
	if s.Status != "ok" {
		return
	}
	for _, sv := range servers {
		if sv.Error == "" {
			continue
		}
		if slices.ContainsFunc(runs, func(r DNSRun) bool {
			return r.Address == sv.Server && (r.Replies > 0 || r.WithStats().Replies > 0)
		}) || slices.ContainsFunc(servers, func(other dnsServer) bool { return other.Server == sv.Server && other.Ms > 0 }) {
			s.Facts["health.dns"] = "unknown"
			s.Facts["health.dns_conflict"] = "true"
			s.Status = "warn"
			return
		}
	}
	for _, d := range fixes {
		if !d.confirmed(servers, runs) {
			continue
		}
		for _, ip := range d.DHCP {
			if !ipv4Resolver(ip) || slices.Contains(d.Manual, ip) || !answers(ip) {
				continue
			}
			s.Facts["health.dns_manual_dead"] = "true"
			s.Facts["health.dns_manual_adapter"] = d.Adapter
			s.Facts["health.dns_manual_servers"] = strings.Join(d.Manual, ", ")
			s.Evidence["dns_fix"] = d
			return
		}
	}
}

// The IPv4 repair needs evidence for every configured address on this
// adapter. Skipped servers, DNS error replies and incomplete runs cannot
// establish that a resolver is unreachable.
func (d dnsFix) confirmed(servers []dnsServer, runs []DNSRun) bool {
	if d.Index == 0 || d.Adapter == "" || len(d.Manual) == 0 {
		return false
	}
	for _, ip := range d.Manual {
		if !ipv4Resolver(ip) || !slices.ContainsFunc(servers, func(s dnsServer) bool {
			return s.index == d.Index && s.Adapter == d.Adapter && s.Server == ip && s.Manual && s.Error != ""
		}) {
			return false
		}
		if !slices.ContainsFunc(runs, func(r DNSRun) bool {
			return r.Address == ip && len(r.Attempts) == dnsRounds && r.Timeouts == dnsRounds && r.WithStats().Timeouts == dnsRounds
		}) {
			return false
		}
	}
	return true
}

// dnsVerdict: none (no servers), dead_all, dead_some, slow (all answer, the best one slowly), ok.
func dnsVerdict(servers []dnsServer) string {
	if len(servers) == 0 {
		return "none"
	}
	dead, best := 0, int64(0)
	for _, s := range servers {
		if s.Error != "" {
			dead++
		} else if best == 0 || s.Ms < best {
			best = s.Ms
		}
	}
	switch {
	case dead == len(servers):
		return "dead_all"
	case dead > 0:
		return "dead_some"
	case best > dnsSlow.Milliseconds():
		return "slow"
	}
	return "ok"
}

// queryDNS asks one server for a name that can't be in the hosts file; "not found" is an answer too.
func queryDNS(ctx context.Context, server string) (time.Duration, error) {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", net.JoinHostPort(server, "53"))
	}}
	var err error
	for try := range 3 {
		qctx, cancel := context.WithTimeout(ctx, dnsQueryWait)
		t := time.Now()
		_, err = r.LookupNetIP(qctx, "ip4", fmt.Sprintf("whynet-%d-%d.example.com", t.UnixNano()%1e6, try))
		cancel()
		var de *net.DNSError
		if err == nil || errors.As(err, &de) && de.IsNotFound {
			return time.Since(t), nil
		}
	}
	return 0, err
}

func (c *checker) proxy(s *probe.Step) {
	on, server, pac, err := inetProxy()
	s.Facts["health.proxy"], s.Facts["health.proxy_pac"] = "off", "none"
	if err != nil {
		s.Status = "error"
		s.Evidence["error"] = err.Error()
		s.Facts["health.proxy"], s.Facts["health.proxy_pac"] = "unknown", "unknown"
	}
	if on {
		s.Facts["health.proxy"] = proxyState(c.ctx, proxyAddrs(server))
		s.Facts["health.proxy_server"] = server
	}
	if pac != "" {
		s.Facts["health.proxy_pac"] = pacState(c.ctx, pac)
		s.Facts["health.proxy_pac_url"] = pac
	}
	s.Evidence["inet"] = map[string]any{"enabled": on, "server": server, "pac": pac}
	ws, bypass, err := winHTTPProxy()
	switch {
	case err != nil:
		s.Status = "error"
		s.Facts["health.winhttp"] = "unknown"
		s.Evidence["winhttp_error"] = err.Error()
	case ws == "":
		s.Facts["health.winhttp"] = "direct"
	default:
		s.Facts["health.winhttp"] = proxyState(c.ctx, proxyAddrs(ws))
		s.Facts["health.winhttp_server"] = ws
		s.Evidence["winhttp"] = map[string]any{"server": ws, "bypass": bypass}
	}
	if c.ctx.Err() != nil {
		s.Status = "error"
		s.Evidence["error"] = c.ctx.Err().Error()
	} else if s.Status == "ok" && (s.Facts["health.proxy"] == "unknown" || s.Facts["health.proxy_pac"] == "unknown" || s.Facts["health.winhttp"] == "unknown") {
		s.Status = "warn"
	}
}

// proxyAddrs reads a proxy setting ("host:port", "http=h:p;https=h:p", "socks=h:p", with or
// without a scheme). Never pass credentials to the resolver or diagnose an unparsed list as dead.
func proxyAddrs(setting string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(setting, func(r rune) bool { return r == ';' || r == ' ' }) {
		if key, v, ok := strings.Cut(part, "="); ok && !strings.ContainsAny(key, ":@") {
			part = v
		}
		port := "80"
		if scheme, v, ok := strings.Cut(part, "://"); ok {
			part = v
			switch strings.ToLower(scheme) {
			case "http":
			case "https":
				port = "443"
			case "socks", "socks4", "socks5":
				port = "1080"
			default:
				return nil
			}
		}
		part = strings.TrimRight(part[strings.LastIndexByte(part, '@')+1:], "/")
		if net.ParseIP(part) == nil {
			u, err := url.Parse("//" + part)
			if err != nil || u.Hostname() == "" || u.Host != part || strings.HasSuffix(part, ":") {
				return nil
			}
			if p := u.Port(); p != "" {
				if n, err := strconv.ParseUint(p, 10, 16); err != nil || n == 0 {
					return nil
				}
				port = p
			}
			part = u.Hostname()
		}
		part = net.JoinHostPort(part, port)
		if !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

// One listener is enough. Disabling the whole setting requires a confirmed
// local refusal at every address, even when the PC is offline.
func proxyState(ctx context.Context, addrs []string) string {
	return dialProxy(ctx, addrs, (&net.Dialer{}).DialContext)
}

func dialProxy(ctx context.Context, addrs []string, dial func(context.Context, string, string) (net.Conn, error)) string {
	if len(addrs) == 0 || ctx.Err() != nil {
		return "unknown"
	}
	state := "dead"
	for _, a := range addrs {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, err := dial(cctx, "tcp", a)
		cancel()
		if err == nil {
			conn.Close()
			return "ok"
		}
		host, _, _ := net.SplitHostPort(a)
		if !localProxyRefused(host, err) {
			state = "unknown"
		}
	}
	if ctx.Err() != nil {
		return "unknown"
	}
	return state
}

func localProxyRefused(host string, err error) bool {
	if !net.ParseIP(host).IsLoopback() && !strings.EqualFold(host, "localhost") {
		return false
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return false
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Addr != nil {
		addr, ok := op.Addr.(*net.TCPAddr)
		if !ok || !addr.IP.IsLoopback() {
			return false
		}
	}
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)) // WSAECONNREFUSED
}

// Fetch the script directly. A file:// script is only checked for existence.
func pacState(ctx context.Context, u string) string {
	if ctx.Err() != nil {
		return "unknown"
	}
	pu, err := url.Parse(u)
	if err != nil {
		return "unknown"
	}
	if pu.Scheme == "file" {
		path := filepath.FromSlash(strings.TrimPrefix(pu.Path, "/"))
		if pu.Host != "" || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 {
			return "unknown"
		}
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "dead"
		}
		if err != nil || !info.Mode().IsRegular() {
			return "unknown"
		}
		return "ok"
	}
	if pu.Hostname() == "" || (pu.Scheme != "http" && pu.Scheme != "https") {
		return "unknown"
	}
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, "GET", u, nil)
	if err != nil {
		return "unknown"
	}
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		// A failed redirect does not establish that the configured URL is gone.
		var target *url.Error
		if errors.As(err, &target) && target.URL != req.URL.String() {
			return "unknown"
		}
		if requestCtx.Err() == nil && localProxyRefused(pu.Hostname(), err) {
			return "dead"
		}
		return "unknown"
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return "ok"
	case http.StatusNotFound, http.StatusGone:
		if requestCtx.Err() == nil && resp.Request != nil && resp.Request.Response == nil {
			return "dead"
		}
	}
	return "unknown"
}

func (c *checker) hosts(s *probe.Step) {
	c.readHosts(s, hostsPath(), pinCheck{Dial: (&net.Dialer{}).DialContext, DoH: probe.DefaultEnv(c.m).DoH, Wait: 4 * time.Second, Cap: pinCap, Par: 16})
}

func (c *checker) readHosts(s *probe.Step, path string, pc pinCheck) {
	b, err := os.ReadFile(path)
	if err != nil {
		s.Status = "error"
		s.Facts["health.hosts"] = "unreadable"
		s.Evidence["error"] = err.Error()
		return
	}
	lines := parseHosts(string(b))
	c.hostLines = make(map[string]bool, len(lines))
	counts := map[string]int{}
	for _, l := range lines {
		c.hostLines[l.Text] = true
		counts[l.Kind]++
	}
	s.Facts["health.hosts"] = "ok"
	s.Facts["health.hosts_lines"] = strconv.Itoa(len(lines))
	s.Facts["health.hosts_pins"] = strconv.Itoa(counts["pin"])
	s.Facts["health.hosts_blocks"] = strconv.Itoa(counts["block"])
	s.Facts["health.hosts_ncsi"] = strconv.FormatBool(blocksNCSI(lines))
	res, unchecked := pc.run(c.ctx, lines)
	s.Facts["health.hosts_unchecked"] = strconv.Itoa(unchecked)
	byResult := map[string]int{}
	for _, r := range res {
		byResult[r.Result]++
	}
	if unchecked > 0 {
		s.Status = "warn"
		byResult["unchecked"] = unchecked
	}
	s.Evidence["pin_results"] = byResult
	s.Facts["health.hosts_cut"] = strconv.Itoa(byResult["cut"])
	why := map[[2]string]string{}
	for _, r := range res {
		why[[2]string{r.Addr, r.Name}] = r.Result
	}
	failed := failedLines(lines, res)
	var names, addrs, texts, unsureAddrs []string
	var detail, unsure []map[string]string
	for i, v := range pc.judge(c.ctx, failed, why) {
		l := failed[i]
		d := map[string]string{"addr": l.Addr, "why": why[[2]string{l.Addr, l.Names[0]}], "dns": v.Why}
		if v.Why != "moved" { // no names here: a person's own server has a private one
			unsure = append(unsure, d)
			if !slices.Contains(unsureAddrs, l.Addr) {
				unsureAddrs = append(unsureAddrs, l.Addr)
			}
			continue
		}
		d["line"], d["now"] = l.Text, v.Now
		detail, texts, names = append(detail, d), append(texts, l.Text), append(names, l.Names...)
		if !slices.Contains(addrs, l.Addr) {
			addrs = append(addrs, l.Addr)
		}
	}
	s.Facts["health.hosts_unsure"] = strconv.Itoa(len(unsure))
	s.Facts["health.hosts_unsure_found"] = strconv.FormatBool(len(unsure) > 0)
	if len(unsure) > 0 {
		s.Facts["health.hosts_unsure_addrs"], s.Facts["health.hosts_unsure_addrs_more"] = firstOf(unsureAddrs, 1)
		s.Evidence["unsure"] = unsure
	}
	s.Facts["health.hosts_stale"] = strconv.Itoa(len(texts))
	s.Facts["health.hosts_stale_found"] = strconv.FormatBool(len(texts) > 0)
	if len(texts) == 0 {
		return
	}
	s.Facts["health.hosts_stale_names"], s.Facts["health.hosts_stale_more"] = firstOf(names, 2)
	s.Facts["health.hosts_stale_addrs"], s.Facts["health.hosts_stale_addrs_more"] = firstOf(addrs, 1)
	s.Evidence["stale_lines"] = texts // the fix comments out exactly these
	s.Evidence["stale"] = detail
}

// firstOf: the first n items joined, and " (+k)" for the rest ("" when none are left).
func firstOf(items []string, n int) (first, more string) {
	if len(items) <= n {
		return strings.Join(items, ", "), ""
	}
	return strings.Join(items[:n], ", "), fmt.Sprintf(" (+%d)", len(items)-n)
}

func (c *checker) tcp(s *probe.Step) {
	out, err := netsh(c.ctx, "int", "tcp", "show", "global")
	if err != nil {
		s.Status = "error"
		s.Evidence["netsh_error"] = err.Error()
	}
	s.Facts["health.rss"], s.Facts["health.autotuning"] = parseTCPGlobal(out)
	if s.Facts["health.rss"] == "unknown" || s.Facts["health.autotuning"] == "unknown" {
		s.Status = "error"
	}
	paths, err := winsockPaths()
	if err != nil {
		s.Status = "error"
		s.Evidence["winsock_error"] = err.Error()
		s.Facts["health.winsock"] = "unknown"
		return
	}
	foreign := foreignWinsock(paths)
	s.Facts["health.winsock"] = "clean"
	if len(foreign) > 0 {
		s.Facts["health.winsock"] = "foreign"
		s.Facts["health.winsock_names"], _ = firstOf(foreign, 3)
		s.Evidence["winsock_foreign"] = foreign
	}
}

// parseTCPGlobal reads "netsh int tcp show global": its labels follow the Windows language but
// the first two "label : value" lines are always receive-side scaling, then receive window
// auto-tuning, and the values are not translated.
// shortcut: relies on that line order (Windows 10 22H2, 11 26H2); "unknown" when the values don't fit.
func parseTCPGlobal(out string) (rss, autotuning string) {
	rss, autotuning = "unknown", "unknown"
	var vals []string
	for _, line := range strings.Split(out, "\n") {
		if _, v, ok := strings.Cut(line, ":"); ok {
			vals = append(vals, strings.ToLower(strings.TrimSpace(v)))
		}
	}
	if len(vals) >= 2 {
		if slices.Contains([]string{"enabled", "disabled"}, vals[0]) {
			rss = vals[0]
		}
		if slices.Contains([]string{"disabled", "highlyrestricted", "restricted", "normal", "experimental"}, vals[1]) {
			autotuning = vals[1]
		}
	}
	return rss, autotuning
}

// msWinsock are the providers Windows itself installs (file names, lowercase).
var msWinsock = []string{"mswsock.dll", "rsvpsp.dll", "hvsocket.dll", "afunix.dll", "wshbth.dll", "wshqos.dll", "napinsp.dll", "pnrpnsp.dll", "nlansp_c.dll", "winrnr.dll", "wshtcpip.dll"}

// foreignWinsock returns the provider DLLs that are not Windows' own (file names, once each).
func foreignWinsock(paths []string) []string {
	var out []string
	for _, p := range paths {
		name := strings.ToLower(filepath.Base(strings.ReplaceAll(p, `\`, "/")))
		if !slices.Contains(msWinsock, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func (c *checker) mtu(s *probe.Step) {
	if c.adErr != nil {
		s.Status = "error"
		return
	}
	m := c.active.adapter
	if m == nil {
		return
	}
	mtu := m.MTU
	s.Facts["health.mtu"] = strconv.FormatUint(uint64(mtu), 10)
	s.Facts["health.mtu_low"] = strconv.FormatBool(mtu > 0 && mtu < 1500)
	s.Facts["health.mtu_adapter"] = m.Name
}

func (c *checker) clock(s *probe.Step) {
	s.Facts["health.w32time"] = probe.ServiceState("W32Time")
	l := c.local()
	for _, k := range []string{"local.clock", "local.clock_skew_sec"} {
		if v, ok := l.Facts[k]; ok {
			s.Facts[k] = v
		}
	}
	// The site check calls 5 min "wrong" (certificates); here 2 min is already worth a sync.
	if n, err := strconv.Atoi(l.Facts["local.clock_skew_sec"]); err == nil {
		s.Facts["health.clock_off"] = strconv.FormatBool(n > 120 || n < -120)
		s.Facts["health.clock_skew_min"] = strconv.Itoa((max(n, -n) + 30) / 60)
	} else {
		s.Status = "skip"
	}
}

func (c *checker) soft(s *probe.Step) {
	tools, err := probe.RunningTools(c.m.Throttlers)
	if err != nil {
		s.Status = "error"
		s.Evidence["error"] = err.Error()
	}
	s.Facts["health.throttler_found"] = strconv.FormatBool(len(tools) > 0)
	if len(tools) > 0 {
		s.Facts["health.throttler"] = strings.Join(tools, ", ")
	}
	l := c.local()
	for k, v := range l.Facts {
		if strings.HasPrefix(k, "local.dpi_") || k == "local.windivert" {
			s.Facts[k] = v
		}
	}
	if v, ok := l.Evidence["dpi_bypass"]; ok {
		s.Evidence["dpi_bypass"] = v
	}
}
