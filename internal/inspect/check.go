package inspect

import (
	"context"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

type Options struct {
	Kind   string `json:"kind"`
	Amount int    `json:"amount"` // minutes, hours or number of HTTPS attempts
	Host   string `json:"host"`
}

type Result struct {
	Combined *probe.Timeline      `json:"combined,omitempty"`
	Service  *ServiceWatch        `json:"service,omitempty"`
	Traffic  *live.TrafficSummary `json:"traffic,omitempty"`
	Kind     string               `json:"kind"`
	Started  time.Time            `json:"started"`
	Monitor  *live.Monitoring     `json:"monitor,omitempty"`
	Journal  *Journal             `json:"journal,omitempty"`
	Series   *Series              `json:"series,omitempty"`
	Facts    map[string]string    `json:"facts"`
}

type Progress struct {
	Service *ServiceSample    `json:"service,omitempty"`
	Pulse   *live.MonitorTick `json:"pulse,omitempty"`
	Attempt *Attempt          `json:"attempt,omitempty"`
}

func (o Options) Valid() bool {
	switch o.Kind {
	case "monitor":
		return live.ValidMonitorMinutes(o.Amount) && (o.Host == "" || ServerHost(o.Host) != "")
	case "journal":
		return (o.Amount == 1 || o.Amount == 24) && o.Host == ""
	case "series":
		return o.Amount >= 10 && o.Amount <= 30 && ServerHost(o.Host) != ""
	}
	return false
}

// A stop signal finishes a monitoring interval. Cancellation discards the
// in-flight test and never changes the last completed result.
func Run(parent context.Context, markers probe.Markers, o Options, stop <-chan struct{}, progress func(Progress)) (result *Result) {
	return RunWith(parent, markers, o, Extras{}, stop, progress)
}

func RunWith(parent context.Context, markers probe.Markers, o Options, extra Extras, stop <-chan struct{}, progress func(Progress)) (result *Result) {
	if !o.Valid() || parent.Err() != nil {
		return nil
	}
	r := &Result{Kind: o.Kind, Started: time.Now(), Facts: map[string]string{}}
	defer func() {
		if recover() != nil {
			result = nil
		}
		if result != nil {
			result.Facts["tool"] = o.Kind
		}
	}()
	switch o.Kind {
	case "monitor":
		if !runMonitor(parent, markers, o, extra, stop, progress, r) {
			return nil
		}
	case "journal":
		ctx, cancel := context.WithTimeout(parent, 6*time.Second)
		defer cancel()
		r.Journal = readJournal(ctx, r.Started, o.Amount, readLog)
		r.Facts = r.Journal.facts()
	case "series":
		ctx, cancel := context.WithTimeout(parent, 160*time.Second)
		defer cancel()
		r.Series = defaultServer().run(ctx, ServerHost(o.Host), o.Amount, progress)
		if r.Series == nil {
			return nil
		}
		r.Facts = r.Series.facts()
	}
	if parent.Err() != nil {
		return nil
	}
	return r
}
