package health

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

const (
	echoRounds = 12
	spikeUS    = 30_000
	packetWait = 1500 * time.Millisecond
)

type EchoPoint struct {
	State string `json:"state"`
	US    int64  `json:"rtt_us"`
	Spike bool   `json:"spike,omitempty"`
}

type EchoPeer struct {
	ID      string      `json:"id"`
	Sent    int         `json:"sent"`
	Replies int         `json:"replies"`
	Missed  int         `json:"no_echo"`
	Unknown int         `json:"unknown"`
	Median  int64       `json:"median_us"`
	Worst   int64       `json:"worst_us"`
	Spikes  int         `json:"spikes"`
	Points  []EchoPoint `json:"samples"`
}

type EchoSeries struct {
	Times        []time.Time `json:"rounds"`
	Peers        [3]EchoPeer `json:"peers"`
	VPN          bool        `json:"vpn_route,omitempty"`
	SubMS        bool        `json:"both_under_1ms,omitempty"`
	PairedMisses int         `json:"both_missing"`
	PairedSpikes int         `json:"both_spiked"`
}

func controls() [2]netip.Addr {
	return [2]netip.Addr{live.Controls[live.CtlRU], live.Controls[live.CtlWorld]}
}

func sampleEchoes(ctx context.Context, env networkEnv, p pathInfo) *EchoSeries {
	data := &EchoSeries{VPN: p.vpn}
	ext := controls()
	hosts := [3]netip.Addr{p.router, ext[0], ext[1]}
	for i, id := range []string{"gateway", "ru", "world"} {
		data.Peers[i].ID = id
	}
	// Overlap slow requests so one silent peer cannot stretch the schedule.
	// A stalled scheduler must not release a burst of missed rounds at once.
	type round struct {
		at     time.Time
		points []EchoPoint
	}
	first := time.Now()
	rounds := collect(ctx, echoRounds, func(index int) round {
		due := first.Add(time.Duration(index) * env.interval)
		if !waitFor(ctx, due) || time.Since(due) > max(env.interval/2, 100*time.Millisecond) {
			return round{}
		}
		r := round{at: time.Now()}
		r.points = collect(ctx, len(hosts), func(i int) EchoPoint {
			if !hosts[i].IsValid() {
				return EchoPoint{State: "absent"}
			}
			d, state := env.echo(hosts[i], 60, false, packetWait)
			return EchoPoint{State: state, US: d.Microseconds()}
		})
		return r
	})
	for _, r := range rounds {
		if r.at.IsZero() {
			continue
		}
		data.Times = append(data.Times, r.at)
		for i, sample := range r.points {
			if sample.State == "" {
				sample.State = "unknown"
			}
			if sample.State != "absent" {
				data.Peers[i].Points = append(data.Peers[i].Points, sample)
			}
		}
	}
	data.calculate()
	return data
}

func medianUS(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return (v[len(v)/2] + v[(len(v)-1)/2]) / 2
}
func (p EchoPoint) missed() bool { return p.State == "timeout" || p.State == "unreachable" }
func (d *EchoSeries) calculate() {
	for i := range d.Peers {
		p := &d.Peers[i]
		var times []int64
		for _, x := range p.Points {
			switch {
			case x.State == "ok":
				p.Replies++
				times = append(times, x.US)
				p.Worst = max(p.Worst, x.US)
			case x.missed():
				p.Missed++
			default:
				p.Unknown++
			}
		}
		p.Sent = p.Replies + p.Missed
		p.Median = medianUS(times)
		if p.Replies < 5 {
			continue
		}
		for j, x := range p.Points {
			if x.State == "ok" && x.US >= p.Median+spikeUS {
				p.Spikes++
				p.Points[j].Spike = true
			}
		}
	}
	left, right := d.Peers[1], d.Peers[2]
	d.SubMS = left.Replies >= 5 && right.Replies >= 5 && left.Median < 1000 && right.Median < 1000
	for i := range min(len(left.Points), len(right.Points)) {
		a, b := left.Points[i], right.Points[i]
		if a.missed() && b.missed() {
			d.PairedMisses++
		}
		if a.Spike && b.Spike {
			d.PairedSpikes++
		}
	}
}

func (d *EchoSeries) lossStep(s *probe.Step) {
	s.Evidence["echo"] = d
	f := s.Facts
	f["health.echo_local"] = strconv.FormatBool(d.SubMS)
	f["health.echo_vpn"] = strconv.FormatBool(d.VPN)
	f["health.paired_misses"] = strconv.Itoa(d.PairedMisses)
	f["health.echo_both"] = strconv.FormatBool(!d.SubMS && d.PairedMisses > 0 && d.Peers[1].Replies > 0 && d.Peers[2].Replies > 0)
	anyMixed := false
	for _, p := range d.Peers {
		f["health."+p.ID+"_sent"] = strconv.Itoa(p.Sent)
		f["health."+p.ID+"_missed"] = strconv.Itoa(p.Missed)
		if p.Sent != echoRounds || p.Replies == 0 {
			s.Status = "warn"
		}
		if d.Usable(p) && p.Sent >= 5 && p.Replies > 0 && p.Missed > 0 {
			anyMixed = true
		}
	}
	f["health.echo_mixed"] = strconv.FormatBool(anyMixed)
	if d.SubMS {
		s.Status = "warn"
	}
}

// Usable excludes suspiciously fast external echoes from summaries and
// correlations. Keep the samples and the independent gateway measurement.
func (d *EchoSeries) Usable(p EchoPeer) bool { return !d.SubMS || p.ID == "gateway" }
func (d *EchoSeries) pingStep(s *probe.Step) {
	f := s.Facts
	f["health.paired_spikes"] = strconv.Itoa(d.PairedSpikes)
	f["health.ping_local"] = strconv.FormatBool(d.SubMS)
	count := 0
	for _, p := range d.Peers {
		f["health."+p.ID+"_spikes"] = strconv.Itoa(p.Spikes)
		if p.Sent != echoRounds {
			s.Status = "warn"
		}
		if d.Usable(p) {
			count += p.Spikes
		}
		if p.Replies >= 5 {
			f["health."+p.ID+"_median_ms"] = strconv.FormatInt((p.Median+500)/1000, 10)
			f["health."+p.ID+"_max_ms"] = strconv.FormatInt((p.Worst+500)/1000, 10)
		} else {
			s.Status = "warn"
		}
	}
	if d.SubMS || len(d.Times) != echoRounds {
		s.Status = "warn"
	}
	f["health.ping_spikes"] = strconv.Itoa(count)
	f["health.ping_varied"] = strconv.FormatBool(count > 0)
}

func (d *EchoSeries) trafficPoints() []live.TrafficPoint {
	var out []live.TrafficPoint
	for i, at := range d.Times {
		for _, p := range d.Peers {
			if d.Usable(p) && i < len(p.Points) && (p.Points[i].Spike || (p.Replies > 0 && p.Points[i].missed())) {
				out = append(out, live.TrafficPoint{At: at, Kind: "spike"})
				break
			}
		}
	}
	return out
}

// Each entry is an independent DF echo. These form a lower bound along
// each path, not an exact route MTU or a value to apply to the adapter.
type PacketTest struct {
	Bytes int    `json:"packet_bytes"`
	State string `json:"state"`
}
type PacketPath struct {
	ID      string       `json:"id"`
	Largest int          `json:"largest_reply"`
	TooBig  int          `json:"smallest_rejection,omitempty"`
	Tests   []PacketTest `json:"tests"`
}

func packetSizes(mtu int) []int {
	if mtu <= 28 || mtu > 1500 {
		mtu = 1500
	}
	var sizes []int
	for _, n := range []int{576, 1200, 1280, 1360, 1400, 1450, 1492} {
		if n < mtu {
			sizes = append(sizes, n)
		}
	}
	return append(sizes, mtu)
}

func pathMTU(ctx context.Context, env networkEnv, p pathInfo, s *probe.Step) {
	// Never send above the selected interface's configured IPv4 MTU.
	mtu := 0
	if p.adapter != nil {
		mtu = int(p.adapter.MTU)
	}
	sizes := packetSizes(mtu)
	target := sizes[len(sizes)-1]
	hosts := controls()
	first := time.Now().Add(env.interval / 2)
	paths := collect(ctx, len(hosts), func(i int) PacketPath {
		v := PacketPath{ID: []string{"ru", "world"}[i]}
		v.Tests = collect(ctx, len(sizes), func(j int) PacketTest {
			n := sizes[j]
			at := first.Add(time.Duration(j) * env.interval)
			if !waitFor(ctx, at) || time.Since(at) > max(env.interval/2, 100*time.Millisecond) {
				return PacketTest{n, "unknown"}
			}
			_, state := env.echo(hosts[i], n, true, packetWait)
			return PacketTest{n, state}
		})
		for j, test := range v.Tests {
			n := sizes[j]
			if test.State == "" {
				v.Tests[j] = PacketTest{n, "unknown"}
			}
			switch test.State {
			case "ok":
				v.Largest = n
			case "too_big":
				if v.TooBig == 0 {
					v.TooBig = n
				}
			}
		}
		return v
	})
	s.Evidence["paths"] = paths
	f := s.Facts
	f["health.df_max"] = strconv.Itoa(target)
	f["health.df_vpn"] = strconv.FormatBool(p.vpn)
	explicit := false
	for _, v := range paths {
		if len(v.Tests) != len(sizes) || v.Largest == 0 || v.Largest < target && v.TooBig == 0 || v.TooBig > 0 && v.TooBig <= v.Largest {
			s.Status = "warn"
		}
		if v.ID == "" {
			continue
		}
		if v.Largest > 0 {
			f["health.df_"+v.ID] = strconv.Itoa(v.Largest)
		}
		if v.TooBig > 0 {
			f["health.df_"+v.ID+"_rejected"] = strconv.Itoa(v.TooBig)
		}
		if v.Largest > 0 && v.TooBig > v.Largest {
			explicit = true
		}
	}
	f["health.df_rejected"] = strconv.FormatBool(explicit)
}
