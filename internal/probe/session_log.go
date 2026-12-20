package probe

import (
	"slices"
	"time"
)

// Timeline uses absolute timestamps across independently started probes.
// Only category identifiers and numbers are retained, never message text.
type Timeline struct {
	From     time.Time         `json:"from"`
	To       time.Time         `json:"to"`
	Events   []TimedEvent      `json:"events,omitempty"`
	Coverage map[string]string `json:"windows"`
	Partial  bool              `json:"partial,omitempty"`
	Controls int               `json:"control_samples,omitempty"`
}
type TimedEvent struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail,omitempty"`
	Value  int       `json:"value,omitempty"`
	Other  int       `json:"other,omitempty"`
}

func (l *Timeline) Add(e TimedEvent) {
	if e.At.Before(l.From) || e.At.After(l.To) {
		return
	}
	if len(l.Events) >= 1536 {
		l.Partial = true
		return
	}
	e.At = e.At.In(l.From.Location())
	l.Events = append(l.Events, e)
}
func (l *Timeline) Sort() {
	slices.SortStableFunc(l.Events, func(a, b TimedEvent) int { return a.At.Compare(b.At) })
}
