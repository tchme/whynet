package probe

import (
	"context"
	"time"
)

// All times share the bookmark clock. Keep only the asset role and the
// observed filesystem transition, never a path, AppID, hash or screenshot.
type SteamTimeline struct {
	Polls   int           `json:"polls"`
	Events  []SteamChange `json:"changes,omitempty"`
	TCPAtS  []float64     `json:"tcp_at_s,omitempty"`
	Partial bool          `json:"partial,omitempty"`
}

type SteamChange struct {
	AtS   float64 `json:"at_s"`
	Asset string  `json:"asset"`
	Kind  string  `json:"kind"`
}

type fileWatch struct {
	last    steamFile
	changed time.Duration
	pending bool
}

func (f *fileWatch) sample(t *SteamTimeline, asset string, x steamFile, at time.Duration) {
	prev := f.last
	f.last = x
	kind := ""
	switch {
	case x.state != "missing" && x.state != "present":
		t.Partial = true
		if prev.state != x.state {
			kind = "unknown"
		}
	case prev.state != "present" && prev.state != "missing":
		kind = x.state
	case prev.state == "missing" && x.state == "present":
		kind = "appeared"
	case prev.state == "present" && x.state == "missing":
		kind = "removed"
	case x.state == "present" && (prev.path != x.path || prev.size != x.size || !prev.modified.Equal(x.modified)):
		kind = "changed"
	case x.state == "present" && f.pending && x.size > 0 && at-f.changed >= 500*time.Millisecond:
		kind = "settled"
	}
	if kind == "" {
		return
	}
	f.pending = kind == "appeared" || kind == "changed"
	f.changed = at
	if len(t.Events) >= maxAppEvents {
		t.Partial = true
		return
	}
	t.Events = append(t.Events, SteamChange{sec(at), asset, kind})
}

// A separate worker keeps a busy disk from blocking the TCP sampler or
// delaying the Stop button. No image bytes are read during reproduction.
func (s *SteamSelection) trace(ctx context.Context, start time.Time) func(time.Time) *SteamTimeline {
	done := make(chan struct{})
	result := make(chan *SteamTimeline, 1)
	go func() {
		t := &SteamTimeline{}
		defer func() {
			if recover() != nil {
				t.Partial = true
			}
			result <- t
		}()
		if s == nil {
			t.Partial = true
			return
		}
		r := openSteam(s.dir)
		if r == nil {
			t.Partial = true
			return
		}
		defer r.root.Close()
		var icon, hero fileWatch
		var prev time.Duration
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			a, b := r.selectedFiles(s.meta)
			at := time.Since(start)
			if at-prev > 750*time.Millisecond {
				t.Partial = true
				icon, hero = fileWatch{}, fileWatch{}
			}
			t.Polls++
			icon.sample(t, "icon", a, at)
			hero.sample(t, "hero", b, at)
			prev = at
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return func(end time.Time) *SteamTimeline {
		close(done)
		select {
		case t := <-result:
			for len(t.Events) > 0 && t.Events[len(t.Events)-1].AtS > sec(end.Sub(start)) {
				t.Events = t.Events[:len(t.Events)-1]
				t.Partial = true
			}
			return t
		case <-time.After(500 * time.Millisecond):
			return &SteamTimeline{Partial: true}
		}
	}
}
