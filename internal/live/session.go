package live

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"runtime/debug"
	"sync"
	"time"

	"whynet/internal/probe"
)

// Env is everything a session touches outside its own logic; tests swap it.
type Env struct {
	Correlate bool
	Traffic   bool // explicit consent for system-wide byte counts
	Echo      EchoFunc
	WiFi      func(guid string) (WiFi, bool, error)
	CPUTimes  func() (idle, total uint64, err error) // the computer's CPU time since boot; nil: not measured
	// The game's frames (stage 3): Frames starts the stream (a UAC prompt; ErrDeclined when refused),
	// nil leaves frames off. Foreground is the exe whose window is in front, ExeName a process's exe
	// (both lower case, "" unknown).
	// stop returns the stream's own error: the recording broke off while it ran.
	Frames     func(onFrame func(pid uint32, at time.Time)) (stop func() error, err error)
	Foreground func() string
	ExeName    func(pid uint32) string
	Adapters   func() ([]probe.Adapter, error)
	RouteIf    func(ip netip.Addr) (uint32, error) // the interface the route to ip leaves through
	Resolve    func(ctx context.Context, input string) (probe.Server, error)
	ASN        func(ctx context.Context, ip string) (asn, name string)
	Local      func(ctx context.Context) probe.Local // the computer: OS, public address, adapters
	Markers    probe.Markers

	Tick         time.Duration // between pings of every link: 500 ms
	Timeout      time.Duration // per echo: 1 s
	TraceEvery   int           // ticks between trace rounds: 10 (5 s)
	WiFiEvery    int           // ticks between Wi-Fi readings: 10
	StandInAfter int           // ticks without a word from the server before a stand-in takes its place: 20 (10 s)
	MaxTicks     int           // the session stops by itself: 7200 (1 hour)
}

// LinkNow is one link as the window shows it while recording.
type LinkNow struct {
	ID   string  `json:"id"`
	Addr string  `json:"addr"`
	Ms   float64 `json:"ms"`  // the latest answer, -1 lost, -2 unmeasured
	Own  int     `json:"own"` // its own trouble so far (a running estimate; the final count comes from the analysis)
}

// Progress is sent about once a second while recording.
type Progress struct {
	TrafficState string               `json:"traffic_state,omitempty"`
	Traffic      []TrafficNow         `json:"traffic,omitempty"`
	Seconds      int                  `json:"seconds"`
	Links        []LinkNow            `json:"links"`
	New          map[string][]float64 `json:"new"` // answers since the previous progress, -1 lost, -2 unmeasured
	Lags         int                  `json:"lags"`
	Game         *GameNow             `json:"game,omitempty"` // frames recorded and a program in front presents them
}

// GameNow is the game as the window shows it while recording: a running estimate.
type GameNow struct {
	Exe    string  `json:"exe"`
	FPS    float64 `json:"fps"`
	Stalls int     `json:"stalls"`
}

// Session records one stability check.
type Session struct {
	signals  []probe.TimedEvent
	meter    *Meter
	env      Env
	input    string
	server   *probe.Server
	started  time.Time
	pathVPN  bool
	tracer   *tracer
	local    chan probe.Local
	onUpdate func(Progress)

	mu      sync.Mutex
	links   []Link
	pingTo  []netip.Addr // where each link is pinged: its address, or the server's stand-in
	samples [][]int32
	wifi    []WiFi
	wifiErr error
	cpu     []int8 // per tick: the computer's CPU load since the previous tick, %, or -1
	cpuErr  error
	lags    []time.Time
	errs    map[string]string
	running running

	framesState string                     // off, recorded, declined, failed
	stopFrames  func() error               //
	framesOnce  sync.Once                  //
	lastFrame   time.Duration              // the latest frame of any program, since the start
	framesCut   bool                       // the recording broke off before the end (stop gave an error)
	fg          []string                   // per tick: the exe in front
	fgNow       string                     //
	frames      map[string][]time.Duration // per exe in front at least once: its frames since the start
	runFrames   map[string]*runFrames      // per exe: the running estimate for the window
	pidExe      map[uint32]string          // owned by the frames callback (one goroutine at a time)

	stop     chan struct{}
	stopOnce sync.Once
	loopDone chan struct{}
	done     chan struct{} // closed when the session ended by itself (MaxTicks or ctx)
	inflight sync.WaitGroup
}

// runFrames is one program's frames as they come: a smoothed frame time and stalls so far.
type runFrames struct {
	front     int           // frames while its window was in front
	last      time.Duration // the previous frame
	avgMs     float64       //
	stalls    int           //
	pending   bool          // a stall waiting for the next tick to confirm its window was still in front
	stallUpTo time.Duration // the end of the last stall counted
}

type running struct {
	emitted int            // ticks already sent to the window
	own     map[string]int // running estimate of each link's own trouble
}

// ErrNoRouter means no network adapter has a gateway: the computer is not on a network.
var ErrNoRouter = errors.New("no gateway")

// Start finds the chain and starts recording. input may be empty (no server), an IP or a name.
// onUpdate (may be nil) gets a Progress about once a second.
func Start(ctx context.Context, env Env, input string, onUpdate func(Progress)) (*Session, error) {
	s := &Session{env: env, input: input, onUpdate: onUpdate, errs: map[string]string{},
		stop: make(chan struct{}), loopDone: make(chan struct{}), done: make(chan struct{}), local: make(chan probe.Local, 1),
		running: running{own: map[string]int{}}}
	if input != "" {
		srv, err := env.Resolve(ctx, input)
		if err != nil {
			return nil, err
		}
		s.server = &srv
	}
	router, kind, err := s.findRouter()
	if err != nil {
		return nil, err
	}
	s.framesState = "off"
	if env.Traffic {
		s.meter = NewMeter()
		if env.Frames == nil {
			_ = s.meter.Open(time.Hour+time.Minute, nil)
		} else {
			// Combine the two requested jobs behind a single UAC prompt.
			env.Frames = func(notify func(uint32, time.Time)) (func() error, error) {
				err := s.meter.Open(time.Hour+time.Minute, notify)
				return s.meter.Close, err
			}
		}
	}
	if env.Frames != nil { // before anything else: the UAC prompt waits for the person
		s.frames, s.runFrames, s.pidExe = map[string][]time.Duration{}, map[string]*runFrames{}, map[uint32]string{}
		stop, err := env.Frames(s.onFrame)
		switch {
		case errors.Is(err, ErrDeclined):
			s.framesState = "declined"
		case err != nil:
			s.framesState, s.errs["frames"] = "failed", err.Error()
		default:
			s.framesState, s.stopFrames = "recorded", stop
		}
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.local <- probe.Local{Evidence: map[string]any{"panic": fmt.Sprint(r)}}
			}
		}()
		s.local <- env.Local(ctx)
	}()

	traceTo := Controls[CtlRU]
	if s.server != nil {
		traceTo = s.server.IP
	}
	s.tracer = newTracer(traceTo)
	s.tracer.round(env.Echo, env.Timeout) // the first round finds the node beyond the router

	s.links = []Link{{ID: Router, Addr: router, Kind: kind}}
	if b := s.tracer.firstBeyond(router); b.IsValid() {
		bk := "isp"
		if s.pathVPN {
			bk = "vpn"
		}
		s.links = append(s.links, Link{ID: Beyond, Addr: b, Kind: bk})
	}
	s.links = append(s.links, Link{ID: CtlRU, Addr: Controls[CtlRU]}, Link{ID: CtlWorld, Addr: Controls[CtlWorld]})
	if s.server != nil {
		s.links = append(s.links, Link{ID: Target, Addr: s.server.IP, Name: s.server.Name})
	}
	for _, l := range s.links {
		s.pingTo = append(s.pingTo, l.Addr)
	}
	s.samples = make([][]int32, len(s.links))
	s.mu.Lock()
	s.started = time.Now()
	s.mu.Unlock()
	go s.loop(ctx)
	return s, nil
}

// findRouter picks the gateway of the physical adapter that carries traffic. With a VPN client on
// this PC the default route goes through the VPN adapter; the router is still the physical
// adapter's gateway, reachable on the LAN, and the path beyond it is the VPN's.
func (s *Session) findRouter() (router netip.Addr, kind string, err error) {
	ads, err := s.env.Adapters()
	if err != nil {
		return router, "", err
	}
	best, _ := s.env.RouteIf(Controls[CtlRU])
	var pick *probe.Adapter
	for i := range ads {
		a := &ads[i]
		if a.Index == best && s.env.Markers.IsVPN(*a) {
			s.pathVPN = true
		}
	}
	for i := range ads {
		a := &ads[i]
		if s.env.Markers.IsVPN(*a) || ipv4Gateway(*a) == "" {
			continue
		}
		if pick == nil || a.Index == best {
			pick = a
		}
	}
	if pick == nil {
		return router, "", ErrNoRouter
	}
	router, err = netip.ParseAddr(ipv4Gateway(*pick))
	return router, pick.Kind, err
}

func ipv4Gateway(a probe.Adapter) string {
	for _, g := range a.Gateways {
		if ip, err := netip.ParseAddr(g); err == nil && ip.Is4() && !ip.IsUnspecified() {
			return g
		}
	}
	return ""
}

func (s *Session) guard(part string) {
	if r := recover(); r != nil {
		s.mu.Lock()
		s.errs[part] = fmt.Sprintf("panic: %v\n%s", r, debug.Stack())
		s.mu.Unlock()
	}
}

func (s *Session) loop(ctx context.Context) {
	defer close(s.loopDone)
	defer s.guard("loop")
	tick := time.NewTicker(s.env.Tick)
	defer tick.Stop()
	routerGUID := ""
	if s.links[0].Kind == "wifi" {
		if ads, err := s.env.Adapters(); err == nil {
			for _, a := range ads {
				if g := ipv4Gateway(a); g == s.links[0].Addr.String() {
					routerGUID = a.GUID
				}
			}
		}
	}
	tracing := false
	var traceMu sync.Mutex
	var cpuPrev [2]uint64
	for t := 0; ; t++ {
		s.ping(t)
		s.readCPU(&cpuPrev)
		s.readForeground()
		if s.env.TraceEvery > 0 && t > 0 && t%s.env.TraceEvery == 0 {
			traceMu.Lock()
			if !tracing {
				tracing = true
				s.inflight.Add(1)
				go func() {
					defer s.inflight.Done()
					defer func() { traceMu.Lock(); tracing = false; traceMu.Unlock() }()
					defer s.guard("trace")
					s.tracer.round(s.env.Echo, s.env.Timeout)
				}()
			}
			traceMu.Unlock()
		}
		if s.links[0].Kind == "wifi" && s.env.WiFiEvery > 0 && t%s.env.WiFiEvery == 0 {
			s.inflight.Add(1)
			go func() {
				defer s.inflight.Done()
				defer s.guard("wifi")
				w, ok, err := s.env.WiFi(routerGUID)
				s.mu.Lock()
				defer s.mu.Unlock()
				if err != nil {
					s.wifiErr = err
				} else if ok {
					s.wifi = append(s.wifi, w)
					if s.env.Correlate {
						s.signals = signalChanges(s.signals, w.Signal, time.Now())
					}
				}
			}()
		}
		if t == s.env.StandInAfter {
			s.standIn(t)
		}
		if t%2 == 1 && s.onUpdate != nil {
			s.update(t)
		}
		if s.env.MaxTicks > 0 && t+1 >= s.env.MaxTicks {
			close(s.done)
			return
		}
		select {
		case <-s.stop:
			return
		case <-ctx.Done():
			close(s.done)
			return
		case <-tick.C:
		}
	}
}

// ping sends this tick's echo to every link at once; answers land in their slots as they come.
func (s *Session) ping(t int) {
	s.mu.Lock()
	for li := range s.samples {
		s.samples[li] = append(s.samples[li], skipRTT)
	}
	targets := append([]netip.Addr(nil), s.pingTo...)
	s.mu.Unlock()
	for li, ip := range targets {
		s.inflight.Add(1)
		go func() {
			defer s.inflight.Done()
			defer s.guard("ping")
			r, ok, err := s.env.Echo(ip, 0, s.env.Timeout)
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.pingTo[li] != ip {
				return // a late answer from the server after switching to its stand-in
			}
			switch {
			case err != nil:
				s.errs["ping"] = err.Error()
			case !ok || r.Kind != "reply":
				s.samples[li][t] = lostRTT
			default:
				s.samples[li][t] = int32(r.RTT.Microseconds())
			}
		}()
	}
}

// readCPU records the computer's CPU load since the previous tick; -1 for the first tick or a
// failed read. prev holds the previous idle and total times.
func (s *Session) readCPU(prev *[2]uint64) {
	if s.env.CPUTimes == nil {
		return
	}
	pct := int8(-1)
	idle, total, err := s.env.CPUTimes()
	if err == nil {
		if d := total - prev[1]; prev[1] > 0 && total > prev[1] {
			busy := d - min(idle-prev[0], d)
			pct = int8((100*busy + d/2) / d)
		}
		*prev = [2]uint64{idle, total}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.cpuErr = err
	}
	s.cpu = append(s.cpu, pct)
}

// readForeground records the exe in front this tick, while frames are recorded.
func (s *Session) readForeground() {
	if s.stopFrames == nil || s.env.Foreground == nil {
		return
	}
	exe := s.env.Foreground()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fg = append(s.fg, exe)
	// A stall counts once its window is still in front a tick later, as in the analysis: a game slows
	// down the moment the person switches away, before this tick sees the switch (Valorant and
	// Frostpunk, 2026-11-17: one stall counted live, none in the analysis).
	for e, rf := range s.runFrames {
		if rf.pending && e == exe && e == s.fgNow {
			rf.stalls++
		}
		rf.pending = false
		if exe != s.fgNow {
			rf.last = 0 // the gap across a switch is no stall
		}
	}
	s.fgNow = exe
	if _, ok := s.frames[exe]; !ok && exe != "" {
		s.frames[exe] = nil // from now on its frames are kept
	}
}

// onFrame keeps one frame of a program that has been in front, and updates the running estimate.
func (s *Session) onFrame(pid uint32, at time.Time) {
	defer s.guard("frames")
	exe, ok := s.pidExe[pid]
	if !ok && s.env.ExeName != nil {
		// shortcut: a PID reused by another program within the hour keeps the first name; key by
		// PID + start time if a report ever shows a wrong game.
		exe = s.env.ExeName(pid)
		s.pidExe[pid] = exe
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started.IsZero() {
		return
	}
	d := at.Sub(s.started)
	s.lastFrame = max(s.lastFrame, d) // any program: dwm.exe presents all the time, so this says when the stream ended
	fr, kept := s.frames[exe]
	if !kept || d < 0 {
		return
	}
	s.frames[exe] = append(fr, d)
	rf := s.runFrames[exe]
	if rf == nil {
		rf = &runFrames{}
		s.runFrames[exe] = rf
	}
	if exe == s.fgNow {
		rf.front++
		if ms := float64(d-rf.last) / float64(time.Millisecond); rf.last > 0 && ms > 0 && ms <= pauseMs {
			if rf.avgMs > 0 && isStall(ms, rf.avgMs) {
				if rf.last-rf.stallUpTo > stallMerge {
					rf.pending = true // confirmed by the next tick (readForeground)
				}
				rf.stallUpTo = d
			}
			rf.avgMs = smooth(rf.avgMs, ms) // every frame: a game that drops to 17 fps for good shows 17, not its old 169
		}
	}
	rf.last = d
}

// smooth averages frame times: the first one as is, then 5 % per frame.
func smooth(avg, ms float64) float64 {
	if avg == 0 {
		return ms
	}
	return avg*0.95 + ms*0.05
}

// standIn puts the last answering node of the route in place of a server that ignores pings.
func (s *Session) standIn(t int) {
	si := len(s.links) - 1
	if s.server == nil || s.links[si].ID != Target {
		return
	}
	s.mu.Lock()
	answered, missed := false, false
	for _, v := range s.samples[si][:t] {
		answered = answered || v >= 0
		missed = missed || v == lostRTT
	}
	s.mu.Unlock()
	if answered || !missed {
		return
	}
	alt := s.tracer.lastAnswering()
	if !alt.IsValid() || alt == s.links[0].Addr {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links[si].StandIn = alt
	s.pingTo[si] = alt
	for i := range s.samples[si][:t+1] {
		s.samples[si][i] = skipRTT // those pings went to the silent server: not counted
	}
}

// update sends the window what is settled: answers older than the echo timeout.
func (s *Session) update(t int) {
	settled := t + 1 - int(s.env.Timeout/s.env.Tick) // ticks whose answers had their full timeout
	s.mu.Lock()
	p := Progress{Seconds: int(time.Duration(t+1) * s.env.Tick / time.Second), Lags: len(s.lags), New: map[string][]float64{}}
	var game *runFrames
	for exe, rf := range s.runFrames { // the game so far: the most frames in front
		if exe != dwmExe && rf.front > 0 && (game == nil || rf.front > game.front) {
			game, p.Game = rf, &GameNow{Exe: exe}
		}
	}
	if game != nil {
		p.Game.Stalls = game.stalls
		// A stream that stopped must not keep the last fps on screen for ever (ETW flushes every second).
		if s.fgNow == p.Game.Exe && game.avgMs > 0 && time.Since(s.started)-s.lastFrame <= framesStale {
			p.Game.FPS = fps(game.avgMs)
		}
	}
	from := s.running.emitted
	if settled > from {
		trouble := make([]bool, len(s.links))
		for tt := from; tt < settled; tt++ {
			for li, l := range s.links {
				v := s.samples[li][tt]
				trouble[li] = s.troubleNow(li, tt)
				p.New[l.ID] = append(p.New[l.ID], msOf(v))
			}
			// A rough "по его вине" for the live view: trouble while every nearer link was calm.
			for li, l := range s.links {
				if !trouble[li] {
					continue
				}
				calm := true
				for _, id := range nearer(l.ID) {
					for lj, n := range s.links {
						if n.ID == id && trouble[lj] {
							calm = false
						}
					}
				}
				if calm {
					s.running.own[l.ID]++
				}
			}
		}
		s.running.emitted = settled
	}
	for li, l := range s.links {
		now := float64(skipRTT)
		if settled > 0 {
			now = msOf(s.samples[li][settled-1])
		}
		addr := s.pingTo[li].String()
		p.Links = append(p.Links, LinkNow{ID: l.ID, Addr: addr, Ms: now, Own: s.running.own[l.ID]})
	}
	s.mu.Unlock()
	p.TrafficState, p.Traffic = s.meter.Now(time.Now())
	s.onUpdate(p)
}

// troubleNow judges one answer against the link's last two minutes (caller holds mu).
func (s *Session) troubleNow(li, t int) bool {
	v := s.samples[li][t]
	if v == skipRTT {
		return false
	}
	if v == lostRTT {
		return true
	}
	var recent []float64
	for tt := max(0, t-240); tt < t; tt++ {
		if x := s.samples[li][tt]; x >= 0 {
			recent = append(recent, float64(x)/1000)
		}
	}
	if len(recent) < 10 {
		return false
	}
	m := median(recent)
	return float64(v)/1000 > max(3*m, m+50)
}

func msOf(v int32) float64 {
	if v < 0 {
		return float64(v)
	}
	return float64(v/100) / 10
}

// Mark records "лагнуло" now.
func (s *Session) Mark() {
	s.mu.Lock()
	s.lags = append(s.lags, time.Now())
	s.mu.Unlock()
}

// Done is closed when the session ended by itself (after an hour, or when its context ended).
func (s *Session) Done() <-chan struct{} { return s.done }

// Ended is closed when recording stopped, for any reason.
func (s *Session) Ended() <-chan struct{} { return s.loopDone }

// Links are the chain's links as found at the start.
func (s *Session) Links() []Link {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Link(nil), s.links...)
}

// Cancel stops recording; nothing is analyzed.
func (s *Session) Cancel() {
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.loopDone
	s.inflight.Wait()
	s.framesOnce.Do(func() {
		defer s.meter.Close()
		if s.stopFrames != nil {
			if err := s.stopFrames(); err != nil { // the helper exits: no frame arrives after this
				s.mu.Lock()
				s.errs["frames"], s.framesCut = "the frame recording broke off: "+err.Error(), true
				s.mu.Unlock()
			}
		}
	})
}

// FramesState is off, recorded, declined or failed, known once Start returns.
func (s *Session) FramesState() string { return s.framesState }

func (s *Session) Correlate() bool { return s.env.Correlate }

// Finish stops recording and reads it.
func (s *Session) Finish(ctx context.Context) Result {
	s.Cancel()
	hops := s.tracer.result(ctx, s.env.ASN)
	s.mu.Lock()
	rec := recording{links: s.links, samples: s.samples, start: s.started, tick: s.env.Tick,
		hops: hops, wifi: s.wifi, cpu: s.cpu, lags: s.lags, pathVPN: s.pathVPN,
		framesState: s.framesState, fg: s.fg, frames: s.frames, framesCut: s.framesCut, framesEnd: s.lastFrame}
	errs := maps.Clone(s.errs)
	if s.wifiErr != nil {
		errs["wifi"] = s.wifiErr.Error()
	}
	if s.cpuErr != nil {
		errs["cpu"] = s.cpuErr.Error()
	}
	s.mu.Unlock()

	res := analyze(rec)
	res.Signals = s.signals
	if s.meter != nil {
		var points []TrafficPoint
		for _, x := range res.Spikes {
			points = append(points, TrafficPoint{At: x.At, Kind: "spike"})
		}
		for _, x := range res.Lags {
			points = append(points, TrafficPoint{At: x.At, Kind: "mark"})
		}
		res.Traffic = s.meter.Summary(res.Started, time.Now(), points)
	}
	res.Input, res.Server = s.input, s.server
	res.Mask = map[string]string{}
	select {
	case l := <-s.local:
		res.Local = l.Evidence
		maps.Copy(res.Mask, l.Mask)
		for k, v := range l.Facts {
			if k == "local.vpn" || k == "local.proxy" || k == "local.country" || k == "local.dpi_tool" {
				res.Facts[k] = v
			}
		}
	case <-time.After(3 * time.Second):
		errs["computer"] = "the computer's details did not come in time"
	}
	if len(errs) > 0 {
		res.Errors = errs
	}
	return res
}
