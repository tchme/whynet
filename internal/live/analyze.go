package live

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"
)

// LagBefore is how far back a "лагнуло" mark looks for the jump it was about.
const LagBefore = 10 * time.Second

const (
	lostRTT     = -1 // no answer within the timeout
	skipRTT     = -2 // not measured (e.g. a local echo error or a switch to a stand-in)
	minSeconds  = 30
	maxEpisodes = 200
	maxPoints   = 900
	lagAfter    = time.Second
)

// recording is everything a session measured; analyze turns it into a Result.
type recording struct {
	links   []Link
	samples [][]int32 // per link, per tick: answer in µs, or lostRTT / skipRTT
	start   time.Time
	tick    time.Duration
	hops    []Hop
	wifi    []WiFi
	cpu     []int8 // per tick: CPU load %, -1 unknown; empty when not measured
	lags    []time.Time
	pathVPN bool

	framesState string                     // off, recorded, declined, failed
	fg          []string                   // per tick: the exe whose window was in front, "" unknown
	frames      map[string][]time.Duration // per exe: its frames, since the start (only exes that were in front)
	framesCut   bool                       // the recording broke off; framesEnd is the latest frame of any program
	framesEnd   time.Duration              // since the start
}

// nearer lists, for each link, the links between it and this computer.
func nearer(id string) []string {
	switch id {
	case Router:
		return nil
	case Beyond:
		return []string{Router}
	}
	return []string{Router, Beyond}
}

func analyze(r recording) Result {
	res := Result{Started: r.start, Facts: map[string]string{}}
	n := 0
	if len(r.samples) > 0 {
		n = len(r.samples[0])
	}
	res.Seconds = int((time.Duration(n) * r.tick).Seconds())
	idx := map[string]int{}
	for i, l := range r.links {
		idx[l.ID] = i
	}

	// Spikes and losses per link: a spike is an answer over max(3 × median, median + 50 ms).
	event := make([][]bool, len(r.links))
	answered := make([]int, len(r.links))
	medians := make([]float64, len(r.links))
	for li := range r.links {
		ms := answers(r.samples[li])
		answered[li] = len(ms)
		med := median(ms)
		medians[li] = med
		limit := math.Max(3*med, med+50)
		event[li] = make([]bool, n)
		for t, v := range r.samples[li] {
			event[li][t] = v == lostRTT || v >= 0 && float64(v)/1000 > limit
		}
	}
	measured := func(id string, t int) bool {
		li, ok := idx[id]
		return ok && answered[li] > 0 && r.samples[li][t] != skipRTT
	}
	// A slow reply from the router only implicates the local link if both controls
	// show the delay at the same tick. A measured timeout also counts.
	const routerJitterMS = 20
	delayed := func(li, t int) bool {
		return event[li][t] || float64(r.samples[li][t])/1000 >= medians[li]+routerJitterMS
	}
	sharedDelays, missingDelays, missingEvents := 0, 0, 0
	confirmed := make([][]bool, len(r.links))
	for li, l := range r.links {
		confirmed[li] = make([]bool, n)
		if answered[li] == 0 {
			continue
		}
		for t := range n {
			switch l.ID {
			case Router:
				if !delayed(li, t) {
					continue
				}
				ru, world := measured(CtlRU, t), measured(CtlWorld, t)
				if ru && !delayed(idx[CtlRU], t) || world && !delayed(idx[CtlWorld], t) {
					continue
				}
				if !ru || !world {
					if event[li][t] {
						missingEvents++
					}
					if r.samples[li][t] >= 0 {
						missingDelays++
					}
					continue
				}
				confirmed[li][t] = event[li][t]
				if r.samples[li][t] >= 0 {
					sharedDelays++
				}
			case Beyond:
				// The intermediate hop can rate-limit its own replies.
				if !event[li][t] {
					continue
				}
				behind, hit := false, false
				for _, f := range []string{CtlRU, CtlWorld, Target} {
					if measured(f, t) {
						behind = true
						hit = hit || event[idx[f]][t]
					}
				}
				confirmed[li][t] = !behind || hit
			default:
				confirmed[li][t] = event[li][t]
			}
		}
	}
	// "По его вине": confirmed trouble while every nearer link was calm.
	own := make([][]bool, len(r.links))
	for li, l := range r.links {
		own[li] = make([]bool, n)
		for t := range n {
			if !confirmed[li][t] {
				continue
			}
			calm := true
			for _, id := range nearer(l.ID) {
				if j, ok := idx[id]; ok && confirmed[j][t] {
					calm = false
				}
			}
			own[li][t] = calm
		}
	}
	nearerTrouble := func(id string, t int) bool {
		for _, nid := range nearer(id) {
			if j, ok := idx[nid]; ok && confirmed[j][t] {
				return true
			}
		}
		return false
	}

	routerGap := false
	for li, l := range r.links {
		s := LinkStats{Link: l}
		var all, ownView []float64
		prev, jsum, jn := -1.0, 0.0, 0
		for t, v := range r.samples[li] {
			if v == skipRTT {
				continue
			}
			s.Sent++
			if v == lostRTT {
				s.Lost++
			} else {
				ms := float64(v) / 1000
				all = append(all, ms)
				if prev >= 0 {
					jsum += math.Abs(ms - prev)
					jn++
				}
				prev = ms
				// Its own view: nearer links calm, and not a slow answer to its own ping that
				// nothing behind it felt.
				if !nearerTrouble(l.ID, t) && (!event[li][t] || confirmed[li][t]) {
					ownView = append(ownView, ms)
				}
			}
			if event[li][t] {
				s.Events++
			}
			if own[li][t] {
				s.Own++
			}
		}
		s.Median, s.P95, s.Worst = medians[li], percentile(all, 95), slices.Max(append([]float64{0}, all...))
		s.OwnMed, s.OwnP95 = median(ownView), percentile(ownView, 95)
		if jn > 0 {
			s.Jitter = jsum / float64(jn)
		}
		if s.Sent > 0 {
			s.LossPct = pct(s.Lost, s.Sent)
			s.OwnPct = pct(s.Own, s.Sent)
		}
		// Unstable: its own trouble on ≥ 2 % of the moments, or answers that wander (p95 far above
		// the median) while nearer links were calm. An intermediate router (beyond) answers pings
		// to itself slowly by design, so only its confirmed trouble counts.
		unstable := s.OwnPct >= 2 || l.ID != Beyond && s.OwnP95-s.OwnMed >= 50
		if l.ID == Router && len(all) > 0 {
			// Nearest-rank p95 reaches the limit only if more than 5% of all
			// replies were delayed together. Keep the raw percentiles intact.
			enough := func(events, delays int) bool {
				return pct(events, s.Sent) >= 2 || 100*delays > 5*len(all)
			}
			unstable = enough(s.Own, sharedDelays)
			// A gap only matters if the missing controls could change the result.
			routerGap = !unstable && enough(s.Own+missingEvents, sharedDelays+missingDelays)
		}
		switch {
		case s.Sent == 0:
			s.State = "unmeasured"
		case len(all) == 0:
			s.State = "silent"
		case unstable:
			s.State = "unstable"
		default:
			s.State = "stable"
		}
		res.Links = append(res.Links, s)
	}

	res.Facts["live.seconds"] = strconv.Itoa(res.Seconds)
	if res.Seconds < minSeconds {
		res.Facts["live.too_short"] = "true"
	}
	if r.pathVPN {
		res.Facts["live.path_vpn"] = "true"
	}
	state := map[string]string{}
	for _, s := range res.Links {
		state[s.ID] = s.State
		f := "live." + s.ID
		res.Facts[f+"_addr"] = s.Addr.String()
		if s.Sent > s.Lost {
			res.Facts[f+"_median_ms"] = FmtMs(s.Median)
			res.Facts[f+"_p95_ms"] = FmtMs(s.P95)
		}
		if s.Sent > 0 {
			res.Facts[f+"_loss_pct"] = fmtPct(s.LossPct)
			res.Facts[f+"_own_pct"] = fmtPct(s.OwnPct)
		}
		if s.ID == Router && s.Kind != "" {
			res.Facts["live.router_kind"] = s.Kind
		}
		if s.ID == Target && s.StandIn.IsValid() {
			res.Facts["live.server_stand_in"] = s.StandIn.String()
		}
	}
	for _, id := range []string{Router, Beyond, Target} {
		res.Facts["live."+id] = cmp.Or(state[id], "none")
	}
	internet := "partial"
	switch {
	case state[CtlRU] == "unstable" && state[CtlWorld] == "unstable":
		for i, spike := range confirmed[idx[CtlRU]] {
			if spike && confirmed[idx[CtlWorld]][i] {
				internet = "unstable"
				break
			}
		}
	case state[CtlRU] == "silent" && state[CtlWorld] == "silent":
		internet = "silent"
	case state[CtlRU] == "stable" && state[CtlWorld] == "stable" && !routerGap:
		internet = "stable"
	}
	res.Facts["live.internet"] = internet
	// The internet answering in under a millisecond is not the internet: a VPN client's TUN adapter on
	// this PC answers pings itself, so nothing past this PC is measured (Throne/sing-box, live
	// 2026-11-17: 77.88.8.8 and 1.1.1.1 at 0.0 ms, the router at 0.5 ms, a trace of one hop).
	ctl := 0
	for _, s := range res.Links {
		if (s.ID == CtlRU || s.ID == CtlWorld) && s.Sent > s.Lost && s.Median < 1 {
			ctl++
		}
	}
	if ctl == 2 {
		res.Facts["live.fake_answers"] = "true"
	}

	// Spells of trouble, in time order.
	var eps []Episode
	for li, l := range r.links {
		for t := 0; t < n; t++ {
			if !own[li][t] {
				continue
			}
			e := Episode{At: r.start.Add(time.Duration(t) * r.tick), Link: l.ID}
			for ; t < n && own[li][t]; t++ {
				e.Seconds += r.tick.Seconds()
				if v := r.samples[li][t]; v == lostRTT {
					e.Lost++
					res.Facts["live.episode_loss"] = "true" // includes episodes beyond the report cap
				} else {
					e.HasReply = true
					e.WorstMs = math.Max(e.WorstMs, float64(v)/1000)
				}
			}
			eps = append(eps, e)
		}
	}
	sort.SliceStable(eps, func(i, j int) bool { return eps[i].At.Before(eps[j].At) })
	res.Total = len(eps)
	netTrouble := make([]bool, n)
	for li := range r.links {
		for t := range n {
			netTrouble[t] = netTrouble[t] || own[li][t]
		}
	}
	var ft *frameTicks
	res.Frames, ft = analyzeFrames(r, n, netTrouble, res.Facts)
	res.Spikes = eps[:min(len(eps), maxEpisodes)]
	if p := periodic(eps, Router); p > 0 {
		res.Facts["live.router_periodic_s"] = strconv.Itoa(p)
	}

	// "Лагнуло" marks are bookmarks: a person presses the keys a second or three after the lag,
	// so each mark looks back LagBefore for the nearest moment the network jumped (and lagAfter
	// ahead, for an early press). A mark with no jump near it proves nothing on its own: no verdict
	// is drawn from marks.
	for _, at := range r.lags {
		m := LagMark{At: at}
		mark := int(at.Sub(r.start) / r.tick)
		best := -1
		for t := max(mark-int(LagBefore/r.tick), 0); t <= min(mark+int(lagAfter/r.tick), n-1); t++ {
			for li := range r.links {
				if confirmed[li][t] && (best < 0 || abs(t-mark) < abs(best-mark)) {
					best = t
				}
			}
		}
		m.CPU = cpuMax(r.cpu, mark-int(LagBefore/r.tick), mark+int(lagAfter/r.tick)+1)
		if ft != nil { // the game's nearest stall in the same window
			from, to := at.Add(-LagBefore), at.Add(lagAfter)
			for _, sa := range ft.stalls {
				st := r.start.Add(sa.from)
				if st.Before(from) || st.After(to) {
					continue
				}
				if ago := at.Sub(st).Seconds(); !m.Stall || math.Abs(ago) < math.Abs(m.StallAgoS) {
					m.Stall, m.StallAgoS, m.StallMs = true, math.Round(ago*10)/10, math.Round(sa.ms)
				}
			}
		}
		if best >= 0 {
			m.Spike = true
			m.AgoS = math.Round(float64(mark-best)*r.tick.Seconds()*10) / 10
			for li, l := range r.links {
				if v := r.samples[li][best]; v >= 0 {
					m.HasReply = true
					m.WorstMs = math.Max(m.WorstMs, float64(v)/1000)
				}
				if own[li][best] && m.Link == "" {
					m.Link = l.ID // the nearest link that caused it
					m.Lost = r.samples[li][best] == lostRTT
				}
			}
		}
		res.Lags = append(res.Lags, m)
	}
	if len(r.lags) > 0 {
		res.Facts["live.lag_marks"] = strconv.Itoa(len(r.lags))
	}

	if w := summarizeWiFi(r.wifi); w != nil {
		res.WiFi = w
		res.Facts["live.wifi_signal"] = strconv.Itoa(w.AvgSignal)
		if w.Last.Band != "" {
			res.Facts["live.wifi_band"] = w.Last.Band
		}
		if w.Last.RSSI != 0 {
			res.Facts["live.wifi_rssi"] = strconv.Itoa(w.Last.RSSI)
		}
	}
	if c := summarizeCPU(r.cpu); c != nil {
		res.CPU = c
		res.Facts["live.cpu_avg"] = strconv.Itoa(c.Avg)
		res.Facts["live.cpu_max"] = strconv.Itoa(c.Max)
		res.Facts["live.cpu_busy_pct"] = fmtPct(c.BusyPct)
	}
	res.Trace = r.hops
	for _, h := range r.hops {
		if h.Jump {
			res.Facts["live.route_jump_hop"] = strconv.Itoa(h.TTL)
		}
	}
	res.Buckets = buckets(r, n, ft)
	res.Chart = chart(r, n, own, event, ft)
	return res
}

// periodic finds spells of trouble on one link that repeat about every 60 s (the Windows
// background Wi-Fi scan): at least 3 spells, two thirds of the gaps within 55-65 s.
func periodic(eps []Episode, link string) int {
	var starts []time.Time
	for _, e := range eps {
		if e.Link == link {
			starts = append(starts, e.At)
		}
	}
	if len(starts) < 3 {
		return 0
	}
	hit := 0
	for i := 1; i < len(starts); i++ {
		if d := starts[i].Sub(starts[i-1]); d >= 55*time.Second && d <= 65*time.Second {
			hit++
		}
	}
	if hit >= 2 && 3*hit >= 2*(len(starts)-1) {
		return 60
	}
	return 0
}

func summarizeWiFi(ws []WiFi) *WiFiSummary {
	if len(ws) == 0 {
		return nil
	}
	s := &WiFiSummary{Last: ws[len(ws)-1], MinSignal: 101, Readings: len(ws)}
	sum := 0
	for _, w := range ws {
		sum += w.Signal
		s.MinSignal = min(s.MinSignal, w.Signal)
	}
	s.AvgSignal = sum / len(ws)
	return s
}

// CPUBusy is the load a game can stutter at: the CPU has nothing left for it.
const CPUBusy = 90

func summarizeCPU(cpu []int8) *CPUSummary {
	s := &CPUSummary{}
	sum, busy := 0, 0
	for _, v := range cpu {
		if v < 0 {
			continue
		}
		s.Readings++
		sum += int(v)
		s.Max = max(s.Max, int(v))
		if v >= CPUBusy {
			busy++
		}
	}
	if s.Readings == 0 {
		return nil
	}
	s.Avg = (sum + s.Readings/2) / s.Readings
	s.BusyPct = pct(busy, s.Readings)
	return s
}

// cpuMax is the highest CPU load over ticks [from, to); -1 when none was read.
func cpuMax(cpu []int8, from, to int) int {
	m := -1
	for t := max(from, 0); t < min(to, len(cpu)); t++ {
		m = max(m, int(cpu[t]))
	}
	return m
}

// buckets slices the session: 5 s up to 5 minutes, then about 60 rows whatever the length.
func buckets(r recording, n int, ft *frameTicks) []Bucket {
	if n == 0 || r.tick <= 0 {
		return nil
	}
	total := time.Duration(n) * r.tick
	size := 5 * time.Second
	if total > 5*time.Minute {
		size = (total/60 + time.Second - 1).Truncate(time.Second)
	}
	per := max(1, int(size/r.tick))
	var out []Bucket
	for from := 0; from < n; from += per {
		b := Bucket{At: r.start.Add(time.Duration(from) * r.tick), Links: map[string]BucketStats{}, CPU: cpuMax(r.cpu, from, from+per)}
		if ft != nil {
			b.FPSMin, b.Stalls = fpsMin(ft, from, from+per)
		}
		for li, l := range r.links {
			var ms []float64
			lost := 0
			for t := from; t < min(from+per, n); t++ {
				switch v := r.samples[li][t]; {
				case v == lostRTT:
					lost++
				case v >= 0:
					ms = append(ms, float64(v)/1000)
				}
			}
			if len(ms) == 0 && lost == 0 {
				continue
			}
			bs := BucketStats{Lost: lost, Median: median(ms), NoReplies: len(ms) == 0}
			if len(ms) > 0 {
				bs.Min, bs.Max = slices.Min(ms), slices.Max(ms)
			}
			b.Links[l.ID] = bs
		}
		out = append(out, b)
	}
	return out
}

// fpsMin is the game's lowest fps over ticks [from, to) (-1: never in front) and the stalls that
// began in them.
func fpsMin(ft *frameTicks, from, to int) (fps float64, stalls int) {
	fps = -1
	for t := max(from, 0); t < min(to, len(ft.fps)); t++ {
		if v := ft.fps[t]; v >= 0 && (fps < 0 || v < fps) {
			fps = v
		}
		if ft.stall[t] {
			stalls++
		}
	}
	return fps, stalls
}

// chart thins the session to at most maxPoints per link, keeping the worst of each slice.
func chart(r recording, n int, own, event [][]bool, ft *frameTicks) Chart {
	per := max(1, (n+maxPoints-1)/maxPoints)
	c := Chart{Start: r.start, Step: (time.Duration(per) * r.tick).Seconds(), Series: map[string]ChartSeries{}}
	for li, l := range r.links {
		var s ChartSeries
		for from := 0; from < n; from += per {
			worst, lost, st := float64(skipRTT), false, 0
			for t := from; t < min(from+per, n); t++ {
				switch v := r.samples[li][t]; {
				case v == lostRTT:
					lost = true
				case v >= 0:
					worst = math.Max(worst, float64(v)/1000)
				}
				switch {
				case own[li][t]:
					st = 1
				case event[li][t] && st == 0:
					st = 2
				}
			}
			if lost {
				worst = lostRTT
			}
			s.Ms = append(s.Ms, math.Round(worst*10)/10)
			s.State = append(s.State, st)
		}
		c.Series[l.ID] = s
	}
	if len(r.cpu) > 0 {
		for from := 0; from < n; from += per {
			c.CPU = append(c.CPU, cpuMax(r.cpu, from, from+per))
		}
	}
	if ft != nil {
		for from := 0; from < n; from += per {
			f, st := fpsMin(ft, from, from+per)
			c.FPS = append(c.FPS, f)
			c.Stall = append(c.Stall, st)
		}
	}
	return c
}

func answers(samples []int32) []float64 {
	var ms []float64
	for _, v := range samples {
		if v >= 0 {
			ms = append(ms, float64(v)/1000)
		}
	}
	return ms
}

func median(v []float64) float64 { return percentile(v, 50) }

// percentile by the nearest rank; 0 for no values.
func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	i := int(math.Ceil(p/100*float64(len(s)))) - 1
	return s[max(0, min(i, len(s)-1))]
}

func abs(x int) int { return max(x, -x) }

func pct(a, b int) float64 { return math.Round(1000*float64(a)/float64(b)) / 10 }

// FmtMs writes milliseconds with one decimal under 10, whole above.
func FmtMs(v float64) string {
	if v < 10 {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.Itoa(int(math.Round(v)))
}

func fmtPct(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
