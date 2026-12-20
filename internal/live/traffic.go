package live

import (
	"cmp"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"whynet/internal/etw"
	"whynet/internal/probe"
)

// A report identifies other applications by their rank in the session. Only
// the local window sees the executable names, even with report masking off.
type Transfer struct {
	Rank int    `json:"rank"`
	Name string `json:"-"`
	Down int64  `json:"down_bytes_s"`
	Up   int64  `json:"up_bytes_s"`
}
type TrafficNow struct {
	Name string `json:"name"`
	Down int64  `json:"down"`
	Up   int64  `json:"up"`
}
type TrafficPoint struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
}
type TrafficWindow struct {
	TrafficPoint
	Apps []Transfer `json:"apps,omitempty"`
}
type TrafficSummary struct {
	State   string          `json:"state"`
	Seconds int             `json:"seconds"`
	Average []Transfer      `json:"average,omitempty"`
	Windows []TrafficWindow `json:"windows,omitempty"`
	Limited bool            `json:"limited,omitempty"`
}

type rates map[string]Transfer
type appLabel struct {
	at   int64
	name string
}

// One ETW stream is shared with FPS if requested. No endpoints are transferred
// by this job. Memory is bounded even when many short-lived processes run.
type Meter struct {
	mu         sync.Mutex
	excludePID uint32
	state      string
	slots      map[int64]rates
	labels     map[uint32]appLabel
	size       int
	stop       func() error
	until      time.Time
	name       func(uint32, time.Time) string
}

func NewMeter() *Meter {
	return &Meter{slots: make(map[int64]rates), labels: make(map[uint32]appLabel), name: probe.ExeAt}
}

// NewBackgroundMeter excludes the caller's own probes before ranking processes.
func NewBackgroundMeter(pid uint32) *Meter {
	m := NewMeter()
	m.excludePID = pid
	return m
}

func (m *Meter) Open(limit time.Duration, frame func(uint32, time.Time)) error {
	h := etw.Handlers{
		Receive: func(x etw.Traffic) { m.add(x, false) },
		Send:    func(x etw.Traffic) { m.add(x, true) },
	}
	if frame != nil {
		h.Frame = func(x etw.Frame) { frame(x.PID, x.Time) }
	}
	stop, err := etw.Stream(h, limit)
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case errors.Is(err, etw.ErrDeclined):
		m.state = "declined"
		return ErrDeclined
	case err != nil:
		m.state = "failed"
	default:
		if m.state == "" {
			m.state = "recorded"
		}
		m.stop = sync.OnceValue(func() error {
			end := time.Now()
			err := stop()
			m.mu.Lock()
			defer m.mu.Unlock()
			m.until = end
			if err != nil {
				m.state = "interrupted"
			}
			return err
		})
	}
	return err
}

func (m *Meter) Close() error {
	if m != nil && m.stop != nil {
		return m.stop()
	}
	return nil
}

// ETW timestamps are from the packet, not the later delivery to the reader.
func (m *Meter) add(x etw.Traffic, send bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == "overflow" {
		return
	}
	if x.Bytes < 0 || x.Bytes > 1<<48 || x.Time.IsZero() {
		m.state = "overflow"
		return
	}
	if x.PID == 0 || x.PID == m.excludePID || x.Bytes == 0 {
		return
	}
	sec := x.Time.Unix()
	label, ok := m.labels[x.PID]
	if !ok || sec != label.at {
		if len(m.labels) >= 8192 {
			clear(m.labels)
		}
		name := strings.ToLower(filepath.Base(m.name(x.PID, x.Time)))
		if name == "." || name == ".." || strings.ContainsAny(name, "/\\:\r\n\t") || len(name) > 300 {
			name = ""
		}
		label = appLabel{sec, name}
		m.labels[x.PID] = label
	}
	row := m.slots[sec]
	if row == nil {
		row = rates{}
		m.slots[sec] = row
	}
	v, exists := row[label.name]
	if !exists {
		if m.size >= 262144 {
			m.state = "overflow"
			return
		}
		m.size++
		v.Name = label.name
	}
	if send {
		v.Up += x.Bytes
	} else {
		v.Down += x.Bytes
	}
	row[label.name] = v
}
func orderedRates(row rates) []Transfer {
	list := make([]Transfer, 0, len(row))
	for _, x := range row {
		list = append(list, x)
	}
	slices.SortFunc(list, func(a, b Transfer) int {
		if byBytes := cmp.Compare(b.Down+b.Up, a.Down+a.Up); byBytes != 0 {
			return byBytes
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return list
}

// Leave two seconds for buffered kernel events. An observed process without
// a queryable name remains in the total under one unknown group.
func (m *Meter) Now(at time.Time) (string, []TrafficNow) {
	if m == nil {
		return "", nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != "recorded" {
		return m.state, nil
	}
	row := orderedRates(m.slots[at.Unix()-3])
	var result []TrafficNow
	for _, v := range row[:min(4, len(row))] {
		result = append(result, TrafficNow{v.Name, v.Down, v.Up})
	}
	return m.state, result
}

func (m *Meter) Summary(from, to time.Time, points []TrafficPoint) *TrafficSummary {
	if m == nil {
		return nil
	}
	m.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &TrafficSummary{State: m.state}
	if s.State != "recorded" {
		return s
	}
	if !m.until.IsZero() && m.until.Before(to) {
		to = m.until
	}
	start, end := from.Unix()+1, to.Unix()-2
	if end <= start || end-start > 181*60 {
		s.State = "short"
		return s
	}
	s.Seconds = int(end - start)
	sums := rates{}
	var peak, peakAt int64
	for t := start; t < end; t++ {
		var total int64
		for k, v := range m.slots[t] {
			cur := sums[k]
			cur.Name = k
			cur.Down += v.Down
			cur.Up += v.Up
			sums[k] = cur
			total += v.Down + v.Up
		}
		if total > peak {
			peak, peakAt = total, t
		}
	}
	if peak == 0 {
		s.State = "empty"
		return s
	}
	ranks := map[string]int{}
	for i, v := range orderedRates(sums) {
		v.Rank = i + 1
		ranks[v.Name] = v.Rank
		v.Down /= int64(s.Seconds)
		v.Up /= int64(s.Seconds)
		if i < 256 {
			s.Average = append(s.Average, v)
		} else {
			s.Limited = true
		}
	}
	points = append(slices.Clone(points), TrafficPoint{At: time.Unix(peakAt, 0).In(from.Location()), Kind: "peak"})
	slices.SortStableFunc(points, func(a, b TrafficPoint) int { return a.At.Compare(b.At) })
	for _, p := range points {
		if len(s.Windows) >= 128 {
			s.Limited = true
			break
		}
		sec := p.At.Unix()
		if sec < start || sec >= end {
			s.Limited = true
			continue
		}
		w := TrafficWindow{TrafficPoint: p}
		for i, v := range orderedRates(m.slots[sec]) {
			if i >= 8 {
				s.Limited = true
				break
			}
			v.Rank = ranks[v.Name]
			w.Apps = append(w.Apps, v)
		}
		s.Windows = append(s.Windows, w)
	}
	return s
}
