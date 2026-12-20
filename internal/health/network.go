package health

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
)

// A short, read-only sample taken alongside the Windows configuration checks.
// No measurement is a repair or a reason to run the privileged repair helper.
var NetworkAreas = []string{
	"health_loss", "health_ping", "health_dns_series", "health_traffic",
	"health_events", "health_path_mtu", "health_families", "health_cdn",
}

type networkEnv struct {
	echo            func(netip.Addr, int, bool, time.Duration) (time.Duration, string)
	route           func(netip.Addr) (uint32, error)
	mtu             func(uint64) (uint32, bool)
	dns             func(context.Context, string) string
	counts          func(uint64) (octets, bool)
	connect         func(context.Context, string, string) string
	journal         func(context.Context) *inspect.Journal
	cdn             func(context.Context) []inspect.CDNSample
	interval        time.Duration
	counterInterval time.Duration
}

func networkDefaults() networkEnv {
	return networkEnv{
		echo: live.MeasureEcho, route: live.DefaultEnv(probe.Markers{}).RouteIf, mtu: ipv4MTU,
		dns: lookupOnce, counts: readOctets, connect: connectOnce, cdn: inspect.CheckCDNs,
		interval:        700 * time.Millisecond,
		counterInterval: time.Second,
		journal: func(ctx context.Context) *inspect.Journal {
			r := inspect.Run(ctx, probe.Markers{}, inspect.Options{Kind: "journal", Amount: 24}, nil, nil)
			if r == nil {
				return nil
			}
			return r.Journal
		},
	}
}

// A worker owns its result until it sends it. On a deadline the caller
// leaves the missing slots at their zero value, never a successful sample.
func collect[T any](ctx context.Context, count int, fn func(int) T) []T {
	type item struct {
		index int
		value T
	}
	done := make(chan item, count)
	out := make([]T, count)
	for i := range count {
		if ctx.Err() != nil {
			return out
		}
		go func() {
			r := item{index: i}
			defer func() { recover(); done <- r }()
			if ctx.Err() == nil {
				r.value = fn(i)
			}
		}()
	}
	for range count {
		select {
		case <-ctx.Done():
			return out
		case r := <-done:
			out[r.index] = r.value
		}
	}
	return out
}

// Keep each deadline independent, even when a native provider ignores
// cancellation. A late worker cannot edit the published step.
func networkStep(parent context.Context, limit time.Duration, run func(context.Context, *probe.Step)) func(*probe.Step) {
	return func(s *probe.Step) {
		ctx, cancel := context.WithTimeout(parent, limit)
		defer cancel()
		id := s.ID
		result := collect(ctx, 1, func(_ int) probe.Step {
			row := probe.Step{ID: id, Status: "ok", Facts: map[string]string{}, Evidence: map[string]any{}}
			run(ctx, &row)
			return row
		})[0]
		if result.ID == "" || ctx.Err() != nil {
			s.Status = "error"
			if parent.Err() != nil {
				s.Status = "skip"
			}
			return
		}
		*s = result
	}
}

func waitFor(ctx context.Context, at time.Time) bool {
	d := time.Until(at)
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

type pathInfo struct {
	adapter  *probe.Adapter
	router   netip.Addr
	vpn      bool
	fallback bool
}

// Select one physical adapter before starting the checks. A VPN or an
// unavailable route falls back to the first physical gateway.
func (c *checker) path(env networkEnv) pathInfo {
	var p pathInfo
	ctx, cancel := context.WithTimeout(c.ctx, time.Second)
	defer cancel()
	best := collect(ctx, 1, func(_ int) uint32 {
		idx, err := env.route(live.Controls[live.CtlWorld])
		if err != nil {
			return 0
		}
		return idx
	})[0]
	for _, a := range c.adapters {
		if best != 0 && a.Index == best && c.m.IsVPN(a) {
			p.vpn = true
		}
	}
	for _, a := range c.physical() {
		if best != 0 && a.Index == best {
			p.adapter = &a
			break
		}
		if p.adapter == nil || len(p.adapter.Gateways) == 0 && len(a.Gateways) > 0 {
			p.adapter = &a
		}
	}
	if p.adapter != nil {
		p.fallback = best == 0 || p.adapter.Index != best
		if env.mtu != nil {
			luid := p.adapter.LUID
			if mtu := collect(ctx, 1, func(_ int) uint32 {
				n, ok := env.mtu(luid)
				if !ok {
					return 0
				}
				return n
			})[0]; mtu > 28 {
				p.adapter.MTU = mtu
			}
		}
		for _, g := range p.adapter.Gateways {
			if ip, err := netip.ParseAddr(g); err == nil && ip.Is4() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsMulticast() {
				p.router = ip
				break
			}
		}
	}
	return p
}

func (c *checker) networkChecks(env networkEnv, meter backgroundMeter) map[string]func(*probe.Step) {
	echoes := sync.OnceValue(func() *EchoSeries {
		ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
		defer cancel()
		return sampleEchoes(ctx, env, c.active)
	})
	families := sync.OnceValue(func() *Families {
		ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
		defer cancel()
		return compareFamilies(ctx, env, c.adapters)
	})
	type check = func(context.Context, *probe.Step)
	short := func(f check) func(*probe.Step) { return networkStep(c.ctx, 8*time.Second, f) }
	series := func(f check) func(*probe.Step) { return networkStep(c.ctx, 12*time.Second, f) }
	return map[string]func(*probe.Step){
		"health_loss":       series(func(_ context.Context, s *probe.Step) { echoes().lossStep(s) }),
		"health_ping":       series(func(_ context.Context, s *probe.Step) { echoes().pingStep(s) }),
		"health_dns_series": series(func(ctx context.Context, s *probe.Step) { dnsSeries(ctx, env, c.physical(), s) }),
		"health_traffic": series(func(ctx context.Context, s *probe.Step) {
			if meter != nil {
				defer meter.Close()
			}
			trafficStep(ctx, env, c.active.adapter, echoes, meter, s)
		}),
		"health_events":   short(func(ctx context.Context, s *probe.Step) { journalStep(env.journal(ctx), s) }),
		"health_path_mtu": series(func(ctx context.Context, s *probe.Step) { pathMTU(ctx, env, c.active, s) }),
		"health_ipv6":     short(func(_ context.Context, s *probe.Step) { families().ipv6Step(s, c.adErr) }),
		"health_families": short(func(_ context.Context, s *probe.Step) { families().step(s, c.adErr) }),
		"health_cdn":      short(func(ctx context.Context, s *probe.Step) { cdnStep(env.cdn(ctx), s) }),
	}
}

func journalStep(j *inspect.Journal, s *probe.Step) {
	if j == nil || len(j.Coverage) == 0 {
		s.Status = "error"
		return
	}
	s.Evidence["journal"] = j
	n := 0
	for _, v := range j.Coverage {
		if v == "ok" {
			n++
		}
	}
	if n != len(j.Coverage) {
		s.Status = "warn"
	}
	s.Facts["health.journal_sources"] = strconv.Itoa(n)
	s.Facts["health.journal_entries"] = strconv.Itoa(len(j.Entries))
	var dns, dhcp, disconnect, wifi, reset, wake int
	for _, e := range j.Entries {
		switch {
		case e.Source == "dhcp":
			dhcp++
		case e.Kind == "dns_timeout":
			dns++
		case e.Kind == "reset" || e.Kind == "start_error":
			reset++
		case slices.Contains([]string{"wifi_failed", "wifi_off", "disconnected"}, e.Kind):
			disconnect++
			if e.Kind == "wifi_failed" {
				wifi++
			}
			if e.AfterWake {
				wake++
			}
		}
	}
	for k, v := range map[string]int{"dns": dns, "dhcp": dhcp, "adapter": reset, "disconnects": disconnect, "after_wake": wake, "wifi_failed": wifi} {
		s.Facts["health.journal_"+k] = strconv.Itoa(v)
	}
	s.Facts["health.journal_repeated"] = strconv.FormatBool(dns >= 3 || dhcp >= 2 || reset > 0 || wifi >= 2)
}

func cdnStep(rows []inspect.CDNSample, s *probe.Step) {
	s.Evidence["assets"] = rows
	if len(rows) == 0 {
		s.Status = "error"
		return
	}
	var good, repeated, steam, other, retried, unexpected, unavailable, standins int
	for _, row := range rows {
		if len(row.Attempts) == 0 {
			unavailable++
			continue
		}
		last := row.Attempts[len(row.Attempts)-1]
		switch {
		case last.Stage == "ok":
			good++
			if len(row.Attempts) > 1 {
				retried++
			}
			if row.Kind == "script" {
				other++
			} else {
				steam++
			}
		case last.Stage == "unavailable" || last.Stage == "unknown" || last.Stage == "standin":
			unavailable++
			if last.Stage == "standin" {
				standins++
			}
		case last.Status != 0:
			unexpected++
		case len(row.Attempts) == 2:
			repeated++
		default:
			unavailable++
		}
	}
	for k, v := range map[string]int{"ok": good, "total": len(rows), "steam": steam, "scripts": other, "retried": retried, "failed": repeated, "response": unexpected, "unavailable": unavailable} {
		s.Facts["health.cdn_"+k] = strconv.Itoa(v)
	}
	s.Facts["health.cdn_partial"] = strconv.FormatBool(good > 0 && repeated > 0)
	s.Facts["health.cdn_all_failed"] = strconv.FormatBool(repeated == len(rows))
	s.Facts["health.cdn_standins"] = strconv.Itoa(standins)
	if unavailable > 0 || unexpected > 0 || (repeated > 0 && good == 0 && repeated != len(rows)) {
		s.Status = "warn"
	}
}
