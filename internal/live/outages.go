package live

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"golang.org/x/sys/windows"
	"whynet/internal/probe"
)

// A missed reply is an observation about a single control. A gap in sampling
// (e.g. suspend) is never measured as a network outage.
type Reach struct {
	Replies int `json:"replies"`
	Misses  int `json:"misses"`
	Unknown int `json:"unavailable,omitempty"`
}
type Incident struct {
	Kind     string `json:"kind"`
	Start    int    `json:"start_s"`
	Last     int    `json:"last_seen_s"`
	Restored *int   `json:"restored_s,omitempty"`
	Checks   int    `json:"checks"`
	Router   Reach  `json:"router"`
	RU       Reach  `json:"ru"`
	World    Reach  `json:"world"`
	DNS      Reach  `json:"dns"`
}

// The first reply can be known even when some intervening seconds were not measured.
func (i Incident) RecoveryGap() bool {
	return i.Restored != nil && *i.Restored-i.Start > i.Checks
}

type Minute struct {
	Router Reach `json:"router"`
	RU     Reach `json:"ru"`
	World  Reach `json:"world"`
}
type Monitoring struct {
	MinutesSeen []Minute           `json:"per_minute,omitempty"`
	Signals     []probe.TimedEvent `json:"-"`
	Slower      []SlowPair         `json:"slower,omitempty"`
	SlowCount   int                `json:"slow_count,omitempty"`
	Started     time.Time          `json:"started"`
	Minutes     int                `json:"requested_minutes"`
	Seconds     int                `json:"elapsed_s"`
	Samples     int                `json:"samples"`
	RouterKind  string             `json:"router_kind,omitempty"`
	VPN         bool               `json:"vpn,omitempty"`
	Router      Reach              `json:"router"`
	RU          Reach              `json:"ru"`
	World       Reach              `json:"world"`
	DNS         Reach              `json:"dns"`
	Local       int                `json:"sub_ms_pairs"`
	Gaps        int                `json:"sampling_gaps"`
	Truncated   bool               `json:"truncated,omitempty"`
	Incidents   []Incident         `json:"incidents,omitempty"`
	Period      int                `json:"interval_s,omitempty"`
	Repeated    int                `json:"repeated_incidents,omitempty"`
	PeriodKind  string             `json:"period_kind,omitempty"`
}
type MonitorTick struct {
	RUMs         int          `json:"ru_ms,omitempty"`
	WorldMs      int          `json:"world_ms,omitempty"`
	TrafficState string       `json:"traffic_state,omitempty"`
	Traffic      []TrafficNow `json:"traffic,omitempty"`
	Seconds      int          `json:"seconds"`
	Count        int          `json:"count"`
	Router       string       `json:"router"`
	RU           string       `json:"ru"`
	World        string       `json:"world"`
	DNS          string       `json:"dns"`
}

func (r *Reach) add(x string) {
	switch x {
	case "ok":
		r.Replies++
	case "miss":
		r.Misses++
	case "unknown":
		r.Unknown++
	}
}

type monitorTracker struct {
	Monitoring
	open     int
	previous int
	lastDNS  string
	recent   []SlowPair
	lastSlow int
}

// Each external target is compared with its own recent median. Keep only
// concurrent rises, with the highest pair within a burst, as timing evidence.
type SlowPair struct {
	Second    int `json:"second"`
	RU        int `json:"ru_ms"`
	World     int `json:"world_ms"`
	BaseRU    int `json:"usual_ru_ms"`
	BaseWorld int `json:"usual_world_ms"`
}

func (m *monitorTracker) latency(x MonitorTick) {
	if x.RU != "ok" || x.World != "ok" || x.RUMs < 1 || x.WorldMs < 1 {
		return
	}
	row := SlowPair{Second: x.Seconds, RU: x.RUMs, World: x.WorldMs}
	if len(m.recent) >= 10 {
		var ru, world []int
		for _, p := range m.recent {
			ru = append(ru, p.RU)
			world = append(world, p.World)
		}
		slices.Sort(ru)
		slices.Sort(world)
		row.BaseRU, row.BaseWorld = ru[len(ru)/2], world[len(world)/2]
		if row.RU >= row.BaseRU+30 && row.World >= row.BaseWorld+30 {
			if m.SlowCount == 0 || x.Seconds-m.lastSlow > 2 {
				m.SlowCount++
				if len(m.Slower) < 128 {
					m.Slower = append(m.Slower, row)
				}
			} else if m.SlowCount <= len(m.Slower) {
				last := &m.Slower[len(m.Slower)-1]
				if row.RU+row.World > last.RU+last.World {
					*last = row
				}
			}
			m.lastSlow = x.Seconds
		}
	}
	m.recent = append(m.recent, row)
	if len(m.recent) > 60 {
		m.recent = m.recent[1:]
	}
}

func (m *monitorTracker) observe(x MonitorTick, local bool) {
	if m.Samples > 0 && x.Seconds-m.previous > 2 {
		m.Gaps++
		m.open = 0
		m.lastDNS = ""
		m.recent = nil
	}
	m.latency(x)
	m.previous = x.Seconds
	m.Samples++
	if minute := x.Seconds / 60; minute >= 0 && minute < 180 {
		for len(m.MinutesSeen) <= minute {
			m.MinutesSeen = append(m.MinutesSeen, Minute{})
		}
		row := &m.MinutesSeen[minute]
		row.Router.add(x.Router)
		row.RU.add(x.RU)
		row.World.add(x.World)
	}
	if local {
		m.Local++
	}
	m.Router.add(x.Router)
	m.RU.add(x.RU)
	m.World.add(x.World)
	m.DNS.add(x.DNS)
	if x.DNS != "" {
		m.lastDNS = x.DNS
	}
	kind := ""
	both := x.RU == "ok" && x.World == "ok"
	switch {
	case x.RU == "miss" && x.World == "miss":
		kind = "external"
	case both && x.DNS == "miss":
		kind = "dns"
	}
	if n := len(m.Incidents); n > 0 && !m.Truncated {
		i := &m.Incidents[n-1]
		// An unknown tick ends the run of misses but the next reply can still close it.
		nearby := i.Kind == "external" && i.Restored == nil && x.Seconds-i.Last <= 2
		switch {
		case nearby && (x.RU == "ok" || x.World == "ok"), m.open != 0 && i.Kind == "dns" && x.DNS == "ok":
			at := x.Seconds
			i.Restored = &at
			m.open = 0
		case i.Kind == "dns" && both && (x.DNS == "" || x.DNS == "unknown"):
			return // a skipped DNS check cannot establish recovery
		case kind != i.Kind, kind == "external" && x.Seconds-i.Last > 1:
			m.open = 0
		}
	}
	if kind == "" {
		return
	}
	if m.open == 0 {
		if len(m.Incidents) >= 512 {
			m.Truncated = true
			return
		}
		m.Incidents = append(m.Incidents, Incident{Kind: kind, Start: x.Seconds})
		m.open = len(m.Incidents)
	}
	i := &m.Incidents[m.open-1]
	i.Last = x.Seconds
	i.Checks++
	i.Router.add(x.Router)
	i.RU.add(x.RU)
	i.World.add(x.World)
	i.DNS.add(x.DNS)
}

// Require three distinct, closed episodes of the same kind. A long pause
// with missing observations cannot establish a recurring interval.
func (m *Monitoring) intervals() {
	if m.Gaps != 0 || m.Truncated {
		return
	}
	var last, period, n int
	kind := ""
	for _, x := range m.Incidents {
		if x.Restored == nil || x.Kind != kind {
			n, period, kind = 0, 0, x.Kind
			if x.Restored == nil {
				continue
			}
		}
		d := x.Start - last
		last = x.Start
		switch {
		case n == 0 || d < 10:
			n, period = 1, 0
		case period == 0 || d > period+max(2, period/10) || d < period-max(2, period/10):
			n, period = 2, d
		default:
			period = (period*(n-1) + d) / n
			n++
			if n > m.Repeated {
				m.Repeated, m.Period, m.PeriodKind = n, period, x.Kind
			}
		}
	}
}

func (m *Monitoring) Facts() map[string]string {
	f := map[string]string{}
	if m.Samples < 10 || m.RU.Replies == 0 || m.World.Replies == 0 || m.DNS.Replies == 0 ||
		m.Truncated || m.Gaps > 0 || m.RU.Unknown+m.World.Unknown+m.DNS.Unknown > 0 {
		f["watch.partial"] = "true"
	}
	if m.Local >= 5 && m.Local*2 >= m.Samples {
		f["watch.local"] = "true"
	}
	if m.Period > 0 {
		f["watch.repeated"] = "true"
	}
	for _, x := range m.Incidents {
		f["watch."+x.Kind] = "true"
		if x.Kind == "external" && x.Router.Misses >= 2 && x.Router.Replies == 0 && m.Router.Replies > 0 {
			f["watch.gateway"] = "true"
		}
	}
	return f
}

func ValidMonitorMinutes(minutes int) bool { return minutes == 15 || minutes == 60 || minutes == 180 }

// Use a fixed public test name. This is a lookup via the Windows resolver,
// without reading the user's cache or querying a third-party DoH service.
func dnsControl() string {
	var results *windows.DNSRecord
	const wireOnly = 0x100
	err := windows.DnsQuery("example.com.", windows.DNS_TYPE_A, wireOnly, nil, &results, nil)
	if results != nil {
		defer windows.DnsRecordListFree(results, 1)
	}
	if err != nil {
		return "miss"
	}
	for p := results; p != nil; p = p.Next {
		if p.Type == windows.DNS_TYPE_A {
			return "ok"
		}
	}
	return "miss"
}

type monitorProbe struct {
	down   bool
	busy   [4]chan struct{}
	env    Env
	router netip.Addr
	dns    func() string
}
type pulseAnswer struct {
	ms    int
	index int
	state string
	local bool
}

// One outstanding call per target, even on a driver or resolver hang.
func (p *monitorProbe) pulse(ctx context.Context, second int, dns bool) (MonitorTick, bool) {
	answers := make(chan pulseAnswer, 4)
	pending := 0
	var result [4]string
	var delays [4]int
	var local int
	dnsPending := false
	launch := func(index int, ip netip.Addr) {
		if index == 0 && !ip.IsValid() {
			return
		}
		result[index] = "unknown"
		if p.busy[index] == nil {
			p.busy[index] = make(chan struct{}, 1)
		}
		slot := p.busy[index]
		select {
		case slot <- struct{}{}:
		default:
			return
		}
		if index == 3 {
			dnsPending = true
		}
		pending++
		go func() {
			a := pulseAnswer{index: index, state: "unknown"}
			defer func() { recover(); <-slot; answers <- a }()
			if index == 3 {
				a.state = p.dns()
				return
			}
			r, ok, err := p.env.Echo(ip, 0, 650*time.Millisecond)
			if err != nil {
				return
			}
			a.state = "miss"
			if ok && r.Kind == "reply" {
				a.state = "ok"
				a.ms = int(r.RTT.Round(time.Millisecond).Milliseconds())
				a.local = index != 0 && r.RTT < time.Millisecond
			}
		}()
	}
	launch(0, p.router)
	launch(1, Controls[CtlRU])
	launch(2, Controls[CtlWorld])
	if dns {
		launch(3, netip.Addr{})
	}
	timer := time.NewTimer(900 * time.Millisecond)
	defer timer.Stop()
	for pending > 0 {
		select {
		case <-ctx.Done():
			return MonitorTick{}, false
		case <-timer.C:
			// A scheduled DNS query received a full 900 ms. An extra
			// lookup triggered late in this tick might only have had
			// 250 ms, so do not count that timeout as a DNS failure.
			if dns && dnsPending {
				result[3] = "miss"
			}
			pending = 0
		case a := <-answers:
			result[a.index] = a.state
			delays[a.index] = a.ms
			pending--
			if a.index == 3 {
				dnsPending = false
			}
			if !dns && !p.down && result[3] == "" && result[1] == "miss" && result[2] == "miss" {
				launch(3, netip.Addr{})
			}
			if a.local {
				local++
			}
		}
	}
	p.down = result[1] == "miss" && result[2] == "miss"
	return MonitorTick{Seconds: second, Router: result[0], RU: result[1], World: result[2], DNS: result[3], RUMs: delays[1], WorldMs: delays[2]}, local == 2
}

func Monitor(ctx context.Context, env Env, minutes int, done <-chan struct{}, progress func(MonitorTick)) *Monitoring {
	if !ValidMonitorMinutes(minutes) {
		return nil
	}
	m := monitorTracker{Monitoring: Monitoring{Minutes: minutes}}
	p := monitorProbe{env: env, dns: dnsControl}
	route := monitorRoute(ctx, env)
	p.router, m.RouterKind, m.VPN = route.ip, route.kind, route.vpn
	m.Started = time.Now()
	if env.Correlate && m.RouterKind == "wifi" && env.WiFi != nil {
		stop := watchSignal(ctx, env, p.router)
		defer func() { m.Signals = stop() }()
	}
	// On systems whose monotonic clock pauses in sleep, count the wall
	// gap too. The tracker explicitly breaks episodes spanning that gap.
	elapsed := func() time.Duration {
		now := time.Now()
		return max(now.Sub(m.Started), now.Round(0).Sub(m.Started))
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextDNS := 0
	for {
		sec := int(elapsed().Seconds() + 0.5)
		if sec >= minutes*60 {
			if m.Samples > 0 && sec-m.previous > 2 {
				m.Gaps++
			}
			break
		}
		needDNS := sec >= nextDNS || (m.open > 0 && (m.Incidents[m.open-1].Kind == "dns" || m.Incidents[m.open-1].Checks <= 3))
		tick, local := p.pulse(ctx, sec, needDNS)
		if ctx.Err() != nil {
			return nil
		}
		if needDNS {
			nextDNS = sec + 10
		}
		m.observe(tick, local)
		tick.Count = len(m.Incidents)
		tick.DNS = m.lastDNS
		if progress != nil {
			progress(tick)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			m.Seconds = max(sec, int(elapsed().Seconds()))
			m.intervals()
			return &m.Monitoring
		case <-ticker.C:
		}
	}
	m.Seconds = int(elapsed().Seconds())
	m.intervals()
	return &m.Monitoring
}

type routeInfo struct {
	ip   netip.Addr
	kind string
	vpn  bool
}

func monitorRoute(ctx context.Context, env Env) routeInfo {
	found := make(chan routeInfo, 1)
	go func() {
		defer close(found)
		defer func() { recover() }()
		s := &Session{env: env}
		ip, kind, _ := s.findRouter()
		found <- routeInfo{ip, kind, s.pathVPN}
	}()
	select {
	case r := <-found:
		return r
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
	return routeInfo{}
}
