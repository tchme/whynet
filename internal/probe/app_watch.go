package probe

import (
	"net/netip"
	"slices"
	"time"
)

const (
	watchBefore  = 60 * time.Second
	watchAfter   = 10 * time.Second
	maxWatchRows = 512
)

// The timer follows the first mark even if the UI is hidden or slow.
func (m *AppMarks) bounds(now time.Time) (from, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.watch {
		return m.start, time.Time{}
	}
	if !m.trigger.IsZero() {
		now = m.trigger
		until = now.Add(watchAfter)
	}
	from = now.Add(-watchBefore)
	if from.Before(m.start) {
		from = m.start
	}
	return
}

func (m *AppMarks) Remaining() int {
	now := time.Now()
	_, until := m.bounds(now)
	if until.IsZero() {
		return -1
	}
	return max(0, int((until.Sub(now)+time.Second-1)/time.Second))
}

type watchFrame struct {
	at      time.Time
	rows    []tcpRow
	partial bool
}

type watchTCP struct {
	frames []watchFrame
	active map[[2]netip.AddrPort]bool
}

// Keep just this app's rows. A closing handshake can subsequently appear
// with PID 0. Keep it only for sockets observed in the preceding poll.
func (r *watchTCP) add(from, now time.Time, rows []tcpRow, pids map[uint32]bool, failed bool) {
	r.prune(from)
	f := watchFrame{at: now, partial: failed}
	if !failed {
		active := map[[2]netip.AddrPort]bool{}
		for _, row := range rows {
			key := [2]netip.AddrPort{row.Local, row.Remote}
			owned := pids[row.PID]
			if !owned && !(row.PID == 0 && closing(row.State) && r.active[key]) || row.State == tcpListen || !internet(row.Remote.Addr()) {
				continue
			}
			if len(f.rows) >= maxWatchRows {
				f.partial = true
				break
			}
			// A PID 0 close may finish an in-window connection but may not
			// create one when the owning observation aged out of the ring.
			if owned {
				row.PID = 1
				active[key] = true
			}
			f.rows = append(f.rows, row)
		}
		r.active = active
	}
	r.frames = append(r.frames, f)
}

func (r *watchTCP) prune(from time.Time) {
	for len(r.frames) > 0 && r.frames[0].at.Before(from) {
		r.frames[0] = watchFrame{}
		r.frames = r.frames[1:]
	}
}

func (r *watchTCP) result(from, end time.Time) ([]*AppServer, bool, bool) {
	r.prune(from)
	rec := newRecorder()
	rec.start = from
	pids := map[uint32]bool{1: true}
	sampled, partial := false, false
	for _, f := range r.frames {
		if f.at.After(end) {
			break
		}
		if f.partial {
			partial = true
			// A missing table is not evidence that all sockets disappeared.
			continue
		}
		rec.add(f.at, f.rows, pids)
		if !sampled {
			// A stream already established at the left edge may be hours old.
			// It cannot prove a reset within two seconds of establishment.
			for _, c := range rec.conns {
				if !c.estab.IsZero() {
					c.closed = true
				}
			}
		}
		sampled = true
	}
	return rec.result(end), sampled, partial
}

// Reading snapshots are immutable. Recompute per-process peaks and totals
// only at the end so work from outside the retained interval cannot leak in.
type watchReading struct {
	counters counterSnapshot
	hwnd     uintptr
	window   string
	disk     *DiskRate
	scanned  map[counterID]bool
	modules  []string
	partial  bool
}

type watchActivity struct {
	readings []watchReading
	steam    *SteamActivity
}

func (a *watchActivity) add(from time.Time, x watchReading) {
	for len(a.readings) > 0 && a.readings[0].counters.at.Before(from) {
		a.readings[0] = watchReading{}
		a.readings = a.readings[1:]
	}
	a.readings = append(a.readings, x)
}

func (a *watchActivity) snapshot(st *SteamActivity) *watchActivity {
	copy := *a
	copy.readings = slices.Clone(a.readings)
	if st != nil {
		data := *st
		copy.steam = &data
	}
	return &copy
}

func trimSteamTimes(st *SteamActivity, from, to float64) {
	for _, list := range []*[]float64{&st.NetworkAtS, &st.TLSAtS, &st.DetailsAtS} {
		var kept []float64
		for _, t := range *list {
			if t >= from && t <= to {
				kept = append(kept, round1(t-from))
			}
		}
		*list = kept
	}
}

func (a *watchActivity) result(start, from, end time.Time, profile string) *AppActivity {
	s := newAppSampler(from, "")
	s.data.Background = true
	s.data.Profile = profile
	if a == nil {
		s.data.Partial = true
		return &s.data
	}
	for _, x := range a.readings {
		if x.counters.at.Before(from) || x.counters.at.After(end) {
			continue
		}
		s.add(x.counters, x.hwnd, x.window, x.disk)
		for id := range x.scanned {
			s.modules(id, x.modules)
		}
		s.data.Partial = s.data.Partial || x.partial
	}
	if a.steam != nil {
		st := *a.steam
		trimSteamTimes(&st, sec(from.Sub(start)), sec(end.Sub(start)))
		s.data.Steam = &st
	}
	return &s.data
}
