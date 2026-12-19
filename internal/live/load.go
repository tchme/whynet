package live

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"
)

// The budget includes both directions' test bodies, not TLS, HTTP or ICMP
// overhead. No user file, cookie, browser session or report is uploaded.
const loadOrigin = "https://speed.cloudflare.com"

func ValidLoadBudget(mib int) bool { return mib == 16 || mib == 64 || mib == 256 }

type LoadResult struct {
	Started    time.Time         `json:"started"`
	Budget     int               `json:"budget_mib"`
	RouterKind string            `json:"router_kind,omitempty"`
	VPN        bool              `json:"vpn"`
	Phases     []LoadPhase       `json:"phases"`
	Facts      map[string]string `json:"facts"`
}

type LoadPhase struct {
	Name     string                `json:"name"`
	State    string                `json:"state"`
	Bytes    int64                 `json:"body_bytes"`
	ActiveMs int64                 `json:"active_ms"`
	Status   int                   `json:"http_status,omitempty"`
	Pings    map[string]*LoadPings `json:"pings"`
}

type LoadPings struct {
	Samples []float64 `json:"samples_ms"` // -1 when a ping sent in this phase was lost
	Median  float64   `json:"median_ms"`
	Lost    int       `json:"lost"`
}

type loadTest struct {
	env                          Env
	client                       *http.Client
	origin                       string
	interval, idle, loaded, rest time.Duration
}

func RunLoad(ctx context.Context, env Env, budget int, progress func(string)) *LoadResult {
	transport := &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: 2}
	defer transport.CloseIdleConnections()
	test := loadTest{env: env, client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		origin: loadOrigin, interval: 150 * time.Millisecond, idle: 3 * time.Second, loaded: 6 * time.Second, rest: 1500 * time.Millisecond}
	return test.run(ctx, budget, progress)
}

func (l loadTest) run(ctx context.Context, budget int, progress func(string)) *LoadResult {
	if !ValidLoadBudget(budget) {
		return nil
	}
	res := &LoadResult{Started: time.Now(), Budget: budget}
	targets := map[string]netip.Addr{CtlRU: Controls[CtlRU], CtlWorld: Controls[CtlWorld]}
	type route struct {
		ip   netip.Addr
		kind string
		vpn  bool
	}
	found := make(chan route, 1)
	go func() {
		defer close(found)
		defer func() { recover() }()
		s := &Session{env: l.env}
		ip, kind, _ := s.findRouter()
		found <- route{ip, kind, s.pathVPN}
	}()
	select {
	case r := <-found:
		if r.ip.IsValid() {
			targets[Router] = r.ip
		}
		res.RouterKind, res.VPN = r.kind, r.vpn
	case <-ctx.Done():
		return nil
	case <-time.After(2 * time.Second):
	}
	for _, name := range []string{"idle", "download", "upload"} {
		if name == "upload" {
			if progress != nil {
				progress("rest")
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(l.rest):
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if progress != nil {
			progress(name)
		}
		p := l.phase(ctx, name, targets, int64(budget)<<19)
		res.Phases = append(res.Phases, p)
	}
	if ctx.Err() != nil {
		return nil
	}
	res.Facts = loadFacts(res.Phases)
	return res
}

type loadMeter struct {
	count     atomic.Int64
	confirmed atomic.Int64
}

// The counting reader sees exactly the bytes consumed by the HTTP client.
// For uploads these are generated zeroes, never a buffer of user data.
type loadReader struct {
	source io.Reader
	meter  *loadMeter
}

func (r loadReader) Read(b []byte) (int, error) {
	var n int
	var err error
	if r.source == nil {
		clear(b)
		n = len(b)
	} else {
		n, err = r.source.Read(b)
	}
	r.meter.count.Add(int64(n))
	return n, err
}

// Each stream owns half the phase budget. A small first request verifies
// the endpoint even when the following request hits the time limit.
func (l loadTest) stream(ctx context.Context, upload bool, left int64, m *loadMeter) (status int) {
	defer func() {
		if recover() != nil {
			status = -1
		}
	}()
	for chunk := int64(256 << 10); left > 0 && ctx.Err() == nil; chunk = 8 << 20 {
		n := min(left, chunk)
		method, url := http.MethodGet, l.origin+"/__down?bytes="+strconv.FormatInt(n, 10)
		var body io.Reader
		if upload {
			method, url = http.MethodPost, l.origin+"/__up"
			body = io.LimitReader(loadReader{meter: m}, n)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			return -1
		}
		req.Header.Set("Cache-Control", "no-store")
		if upload {
			req.ContentLength = n
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		resp, err := l.client.Do(req)
		if err != nil {
			return -1
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return resp.StatusCode
		}
		if upload {
			_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		} else if resp.ContentLength >= 0 && resp.ContentLength != n {
			resp.Body.Close()
			return -1
		} else {
			_, err = io.CopyN(io.Discard, loadReader{source: resp.Body, meter: m}, n)
		}
		resp.Body.Close()
		if err != nil {
			return -1
		}
		left -= n
		m.confirmed.Add(n)
	}
	if left > 0 {
		return -1
	}
	return 0
}

type pingAnswer struct {
	id    string
	index int
	ms    float64
}

func (l loadTest) phase(parent context.Context, name string, targets map[string]netip.Addr, limit int64) LoadPhase {
	idle := name == "idle"
	span := l.loaded
	if idle {
		span = l.idle
	}
	ctx, cancel := context.WithTimeout(parent, span)
	defer cancel()
	p := LoadPhase{Name: name, State: "ok", Pings: map[string]*LoadPings{}}
	for id := range targets {
		p.Pings[id] = &LoadPings{Median: -1}
	}
	var meter loadMeter
	finished := make(chan int, 2)
	pending := 0
	if !idle {
		pending = 2
		for range 2 {
			go func() { finished <- l.stream(ctx, name == "upload", limit/2, &meter) }()
		}
	}
	// Probe only on ticks with actual transfer progress. Do not mix in the
	// TCP/TLS setup or the idle time after a fast connection hits its cap.
	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()
	answers := make(chan pingAnswer, 3*(int(span/l.interval)+2))
	var previous int64
	inflight := 0
	const timeout = 700 * time.Millisecond
	accept := func(a pingAnswer) { p.Pings[a.id].Samples[a.index] = a.ms; inflight-- }
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case status := <-finished:
			pending--
			if status > 0 || status < 0 && ctx.Err() == nil {
				p.State = "failed"
				if status > 0 {
					p.Status = status
				}
			}
			if pending == 0 {
				break loop
			}
		case a := <-answers:
			accept(a)
		case <-ticker.C:
			n := meter.count.Load()
			if !idle && n <= previous {
				continue
			}
			previous = n
			p.ActiveMs += l.interval.Milliseconds()
			for id, ip := range targets {
				ping := p.Pings[id]
				index := len(ping.Samples)
				ping.Samples = append(ping.Samples, -1)
				inflight++
				go func() {
					a := pingAnswer{id, index, -1}
					defer func() { recover(); answers <- a }()
					reply, ok, err := l.env.Echo(ip, 0, timeout)
					if err == nil && ok && reply.Kind == "reply" {
						a.ms = roundLoad(reply.RTT)
					}
				}()
			}
		}
	}
	deadline := ctx.Err() == context.DeadlineExceeded
	cancel()
	// Drain in-flight ICMP replies and the cancelled streams, with a bound
	// even when a network API ignores its deadline.
	drain := time.NewTimer(timeout + 100*time.Millisecond)
	defer drain.Stop()
	for (inflight > 0 || pending > 0) && parent.Err() == nil {
		select {
		case <-parent.Done():
		case <-drain.C:
			p.State = "failed"
			inflight, pending = 0, 0
		case a := <-answers:
			accept(a)
		case status := <-finished:
			pending--
			if status > 0 {
				p.State = "failed"
				p.Status = status
			}
		}
	}
	p.Bytes = meter.count.Load()
	if !idle {
		if meter.confirmed.Load() == 0 || (!deadline && p.Bytes != limit) {
			p.State = "failed"
		}
		if p.State == "ok" && p.ActiveMs < 5*l.interval.Milliseconds() {
			p.State = "short"
		}
	}
	for _, ping := range p.Pings {
		ping.summarize()
	}
	return p
}

func roundLoad(rtt time.Duration) float64 {
	return float64((rtt+50*time.Microsecond)/(100*time.Microsecond)) / 10
}

func (p *LoadPings) summarize() {
	var ok []float64
	p.Lost, p.Median = 0, -1
	for _, v := range p.Samples {
		if v < 0 {
			p.Lost++
		} else {
			ok = append(ok, v)
		}
	}
	if len(ok) > 0 {
		p.Median = median(ok)
	}
}
