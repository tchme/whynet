package inspect

import (
	"context"
	"net/netip"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

// A control reading is taken at the beginning of each HTTPS attempt. It
// cannot establish what the rest of the internet did during the whole wait.
type ServiceSample struct {
	At       time.Time `json:"at"`
	Controls bool      `json:"controls_answered"`
	Attempt
}
type ServiceWatch struct {
	Host        string          `json:"host"`
	Samples     []ServiceSample `json:"samples"`
	Success     int             `json:"success"`
	Errors      int             `json:"errors"`
	WithReplies int             `json:"errors_with_replies"`
	Stopped     string          `json:"stopped,omitempty"`
}
type serviceRecorder struct {
	check   serverTest
	data    ServiceWatch
	uses    map[netip.Addr]int
	next    int
	current ServiceSample
	result  chan Attempt
}

func newService(host string, check serverTest) *serviceRecorder {
	host = ServerHost(host)
	if host == "" {
		return nil
	}
	return &serviceRecorder{check: check, data: ServiceWatch{Host: host}, uses: map[netip.Addr]int{}}
}

// Never wait for TLS or HTTP in the ICMP loop. A hung native resolver
// keeps its own map and is not followed by another worker.
func (s *serviceRecorder) tick(ctx context.Context, x live.MonitorTick, now time.Time) *ServiceSample {
	if s == nil {
		return nil
	}
	last := s.collect(now)
	if x.Seconds < s.next || s.result != nil || s.data.Stopped != "" || ctx.Err() != nil {
		return last
	}
	n := len(s.data.Samples) + 1
	if n > 360 {
		s.data.Stopped = "cap"
		return last
	}
	s.next = x.Seconds + 30
	s.current = ServiceSample{At: now, Controls: x.RU == "ok" && x.World == "ok"}
	ch := make(chan Attempt, 1)
	s.result = ch
	go func() { ch <- s.check.attempt(ctx, s.data.Host, n, s.uses) }()
	return last
}

func (s *serviceRecorder) collect(now time.Time) *ServiceSample {
	if s.result == nil {
		return nil
	}
	x := s.current
	select {
	case x.Attempt = <-s.result:
	default:
		if now.Sub(x.At) < s.check.limit+time.Second {
			return nil
		}
		x.Attempt = Attempt{Number: len(s.data.Samples) + 1, Stage: "unknown", Timeout: true, TotalMs: now.Sub(x.At).Milliseconds()}
	}
	s.result = nil
	d := &s.data
	d.Samples = append(d.Samples, x)
	switch {
	case x.Status == 429:
		d.Stopped = "limit"
	case x.Status == 405 || x.Status == 501:
		d.Stopped = "method"
	case x.Stage == "unavailable" || x.Stage == "unknown":
		d.Stopped = x.Stage
	case x.Stage == "ok":
		d.Success++
	default:
		d.Errors++
		if x.Controls {
			d.WithReplies++
		}
	}
	return &x
}
func (s *serviceRecorder) finish(now time.Time, f map[string]string) *ServiceWatch {
	if s == nil {
		return nil
	}
	s.collect(now)
	d := &s.data
	if s.result != nil {
		// Finishing early cancels the last in-flight request. Do not count
		// a cancellation as a service failure or claim complete coverage.
		d.Stopped = "unfinished"
	}
	if d.Stopped != "" || len(d.Samples) == 0 {
		f["watch.service_partial"] = "true"
	}
	if d.Errors > 0 {
		f["watch.service_errors"] = "true"
	}
	if d.WithReplies > 0 {
		f["watch.service_alone"] = "true"
	}
	return d
}

type Extras struct{ Traffic, Events bool }

func runMonitor(parent context.Context, markers probe.Markers, o Options, extra Extras, stop <-chan struct{}, progress func(Progress), r *Result) bool {
	var meter *live.Meter
	if extra.Traffic {
		meter = live.NewMeter()
		_ = meter.Open(time.Duration(o.Amount+1)*time.Minute, nil)
		defer meter.Close()
	}
	if parent.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(o.Amount)*time.Minute+10*time.Second)
	defer cancel()
	service := newService(o.Host, defaultServer())
	env := live.DefaultEnv(markers)
	env.Correlate = extra.Events
	r.Monitor = live.Monitor(ctx, env, o.Amount, stop, func(p live.MonitorTick) {
		now := time.Now()
		p.TrafficState, p.Traffic = meter.Now(now)
		last := service.tick(ctx, p, now)
		if progress != nil {
			progress(Progress{Pulse: &p, Service: last})
		}
	})
	end := time.Now()
	if r.Monitor == nil {
		return false
	}
	m := r.Monitor
	r.Started = m.Started
	r.Facts = m.Facts()
	r.Service = service.finish(end, r.Facts)
	cancel()
	if meter != nil {
		var points []live.TrafficPoint
		for _, x := range m.Incidents {
			points = append(points, live.TrafficPoint{At: m.Started.Add(time.Duration(x.Start) * time.Second), Kind: x.Kind})
		}
		for _, x := range m.Slower {
			points = append(points, live.TrafficPoint{At: m.Started.Add(time.Duration(x.Second) * time.Second), Kind: "spike"})
		}
		if r.Service != nil {
			for _, x := range r.Service.Samples {
				if x.Stage != "ok" {
					points = append(points, live.TrafficPoint{At: x.At, Kind: "service"})
				}
			}
		}
		r.Traffic = meter.Summary(m.Started, end, points)
	}
	if extra.Events && parent.Err() == nil {
		r.Combined = monitorTimeline(parent, r, end)
	}
	return true
}
