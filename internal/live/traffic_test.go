package live

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"whynet/internal/etw"
)

func TestMeterRanksAndWindows(t *testing.T) {
	m := NewBackgroundMeter(42)
	m.state = "recorded"
	m.name = func(pid uint32, at time.Time) string {
		if pid == 1 {
			return `C:\Private\Sync.exe`
		}
		if pid == 9 {
			return ""
		}
		return "game.exe"
	}
	start := time.Unix(1000, 0)
	at := start.Add(3 * time.Second)
	m.add(etw.Traffic{Time: at, PID: 42, Bytes: 100000000}, true)
	m.add(etw.Traffic{Time: at, PID: 42, Bytes: 100000000}, false)
	m.add(etw.Traffic{Time: at, PID: 1, Bytes: 7500000}, true)
	m.add(etw.Traffic{Time: at, PID: 2, Bytes: 400000}, false)
	m.add(etw.Traffic{Time: at, PID: 3, Bytes: 600000}, false)
	m.add(etw.Traffic{Time: at, PID: 9, Bytes: 50}, false)
	m.add(etw.Traffic{Time: start, PID: 2, Bytes: 100000000}, false)
	m.add(etw.Traffic{Time: start.Add(9 * time.Second), PID: 2, Bytes: 100000000}, true)
	state, top := m.Now(at.Add(3 * time.Second))
	if state != "recorded" || len(top) != 3 || top[0].Name != "sync.exe" || top[0].Up != 7500000 || top[1].Down != 1000000 || top[2].Name != "" {
		t.Fatal(top)
	}
	s := m.Summary(start, start.Add(10*time.Second), []TrafficPoint{{at, "spike"}, {start, "mark"}})
	if s.Seconds != 7 || len(s.Average) != 3 || s.Average[0].Up != 7500000/7 || len(s.Windows) != 2 || s.Windows[0].Apps[1].Rank != 2 || s.Windows[1].Kind != "peak" || !s.Limited {
		t.Fatal(s)
	}
	data, _ := json.Marshal(s)
	if strings.Contains(string(data), "sync") || strings.Contains(string(data), ".exe") || strings.Contains(string(data), "Private") {
		t.Fatal(string(data))
	}
	m.add(etw.Traffic{Bytes: -1}, false)
	if s = m.Summary(start, at, nil); s.State != "overflow" || len(s.Average) > 0 {
		t.Fatal(s)
	}
}
func TestMeterUnavailable(t *testing.T) {
	start := time.Now()
	for _, state := range []string{"declined", "failed", "interrupted", "recorded"} {
		m := NewMeter()
		m.state = state
		if state == "recorded" {
			state = "short"
		}
		if got := m.Summary(start, start.Add(time.Second), nil); got.State != state || len(got.Windows) > 0 {
			t.Fatal(got)
		}
	}
}
