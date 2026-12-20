package inspect

import (
	"context"
	"math"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
)

func newTimeline(ctx context.Context, start, end time.Time, read logReader) *probe.Timeline {
	l := &probe.Timeline{From: start, To: end}
	if end.Before(start) || start.IsZero() {
		l.Partial = true
		return l
	}
	// EvtQuery's timediff() uses the time of the query, which can be
	// minutes after the recording if the application has many servers.
	hours := min(24, max(1, int(time.Since(start)/time.Hour)+1))
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	j := readJournal(ctx, time.Now(), hours, read)
	l.Coverage = j.Coverage
	for _, s := range j.Coverage {
		if s != "ok" {
			l.Partial = true
		}
	}
	for _, e := range j.Entries {
		l.Add(probe.TimedEvent{At: e.At, Source: "windows", Kind: e.Kind, Detail: e.Source, Value: int(e.ID)})
	}
	return l
}
func second(t time.Time, x float64) time.Time { return t.Add(time.Duration(x * float64(time.Second))) }
func addControls(l *probe.Timeline, m *live.Monitoring) {
	if m == nil {
		l.Partial = true
		return
	}
	l.Controls = m.Samples
	if m.Gaps > 0 || m.Truncated || m.Samples == 0 || m.SlowCount > len(m.Slower) || m.RU.Unknown+m.World.Unknown > 0 {
		l.Partial = true
	}
	for _, e := range m.Signals {
		l.Add(e)
	}
	for _, x := range m.Slower {
		l.Add(probe.TimedEvent{At: second(m.Started, float64(x.Second)), Source: "network", Kind: "slower", Value: x.RU, Other: x.World})
	}
	for _, e := range m.Incidents {
		l.Add(probe.TimedEvent{At: second(m.Started, float64(e.Start)), Source: "network", Kind: e.Kind})
		if e.Restored != nil {
			l.Add(probe.TimedEvent{At: second(m.Started, float64(*e.Restored)), Source: "network", Kind: e.Kind + "_restored"})
		}
	}
}
func addTraffic(l *probe.Timeline, traffic *live.TrafficSummary) {
	if traffic == nil {
		return
	}
	if traffic.State != "recorded" || traffic.Limited {
		l.Partial = true
	}
	for _, w := range traffic.Windows {
		if len(w.Apps) == 0 {
			continue
		}
		v := w.Apps[0]
		l.Add(probe.TimedEvent{At: w.At, Source: "traffic", Kind: "top", Detail: w.Kind, Value: v.Rank, Other: int((v.Down + v.Up) / 1024)})
	}
}

func monitorTimeline(ctx context.Context, r *Result, end time.Time) *probe.Timeline {
	l := newTimeline(ctx, r.Started, end, readLog)
	addControls(l, r.Monitor)
	addTraffic(l, r.Traffic)
	if s := r.Service; s != nil {
		last := ""
		for _, x := range s.Samples {
			if x.Stage != "ok" || last != "" && last != "ok" {
				l.Add(probe.TimedEvent{At: x.At, Source: "service", Kind: "request", Detail: x.Stage, Value: x.Status, Other: int(x.TotalMs)})
			}
			last = x.Stage
		}
	}
	l.Sort()
	return l
}

func GameTimeline(ctx context.Context, r *live.Result) *probe.Timeline {
	l := newTimeline(ctx, r.Started, second(r.Started, float64(r.Seconds)+0.999), readLog)
	for _, x := range r.Signals {
		l.Add(x)
	}
	for _, x := range r.Spikes {
		l.Add(probe.TimedEvent{At: x.At, Source: "network", Kind: "spike", Detail: x.Link, Value: int(math.Round(x.WorstMs)), Other: x.Lost})
	}
	if r.Total > len(r.Spikes) {
		l.Partial = true
	}
	if r.Frames != nil {
		for _, x := range r.Frames.Stalls {
			l.Add(probe.TimedEvent{At: x.At, Source: "app", Kind: "frame", Value: int(math.Round(x.Ms))})
		}
	}
	for _, x := range r.Lags {
		l.Add(probe.TimedEvent{At: x.At, Source: "app", Kind: "mark"})
	}
	addTraffic(l, r.Traffic)
	l.Sort()
	return l
}

// Sidecar is only used for an explicit, time-limited app recording. Stop the
// controls before running any follow-up server checks or reading event logs.
func Sidecar(ctx context.Context, markers probe.Markers) func() *live.Monitoring {
	done := make(chan struct{})
	result := make(chan *live.Monitoring, 1)
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		defer close(result)
		defer func() { recover() }()
		env := live.DefaultEnv(markers)
		env.Correlate = true
		result <- live.Monitor(ctx, env, 15, done, nil)
	}()
	return func() *live.Monitoring {
		close(done)
		defer cancel()
		select {
		case <-ctx.Done():
		case m := <-result:
			return m
		case <-time.After(1500 * time.Millisecond):
		}
		return nil
	}
}

func AppTimeline(ctx context.Context, r *probe.AppResult, m *live.Monitoring) *probe.Timeline {
	start := r.Started
	l := newTimeline(ctx, start, second(start, r.Seconds), readLog)
	addControls(l, m)
	add := func(at float64, kind string) {
		l.Add(probe.TimedEvent{At: second(start, at), Source: "app", Kind: kind})
	}
	if a := r.Activity; a != nil {
		if a.Partial {
			l.Partial = true
		}
		if a.Library != nil {
			if a.Library.Status != "recorded" {
				l.Partial = true
			}
			for _, at := range a.LibraryTCP {
				add(at, "tcp")
			}
		}
		if tr := a.Timeline; tr != nil {
			if tr.Partial {
				l.Partial = true
			}
			for _, at := range tr.TCPAtS {
				add(at, "tcp")
			}
			addArtwork(l, tr.Events)
		}
		for _, x := range a.Marks {
			add(x.AtS, "mark")
		}
		slow := false
		for _, x := range a.Samples {
			if x.Window == "timeout" && !slow {
				add(x.AtS, "timeout")
				slow = true
			}
			if x.Window == "ok" && slow {
				add(x.AtS, "reply")
				slow = false
			}
		}
		if a.Steam != nil {
			for _, at := range a.Steam.NetworkAtS {
				add(at, "net")
			}
			for _, at := range a.Steam.TLSAtS {
				add(at, "tls")
			}
			for _, at := range a.Steam.DetailsAtS {
				add(at, "details")
			}
		}
		if d := a.Download; d != nil {
			for _, p := range d.Pauses {
				add(float64(p.From), "pause")
				add(float64(p.To), "resume")
			}
		}
	}
	for _, u := range r.UDP.Servers {
		for _, at := range u.GapAtS {
			add(at, "udp")
		}
	}
	for _, s := range r.Servers {
		if !s.Ad {
			for _, w := range s.Waits {
				add(w.FromS, "tcp_wait")
			}
		}
	}
	l.Sort()
	if r.Activity != nil && r.Activity.Library != nil && r.Activity.Library.Selected {
		return LibraryTimeline(l, r.Activity.Library)
	}
	return l
}

// Only the selected artwork changes. The original observation window,
// network samples and Windows events are never queried again.
func LibraryTimeline(original *probe.Timeline, lib *probe.LibrarySummary) *probe.Timeline {
	if original == nil || lib == nil {
		return original
	}
	l := *original
	l.Events = make([]probe.TimedEvent, 0, len(original.Events)+len(lib.Events))
	for _, e := range original.Events {
		if e.Source != "app" || e.Kind != "artwork" {
			l.Add(e)
		}
	}
	addArtwork(&l, lib.Events)
	l.Sort()
	return &l
}

func addArtwork(l *probe.Timeline, changes []probe.SteamChange) {
	for _, e := range changes {
		if e.Asset != "icon" && e.Asset != "hero" {
			continue
		}
		switch e.Kind {
		case "appeared", "changed", "removed", "settled":
			l.Add(probe.TimedEvent{At: second(l.From, e.AtS), Source: "app", Kind: "artwork", Detail: e.Asset + "." + e.Kind})
		}
	}
}
