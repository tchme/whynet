package live

import "testing"

func TestLatencyPairsStaySeparateFromOutages(t *testing.T) {
	var m monitorTracker
	for sec := range 24 {
		x := MonitorTick{Seconds: sec, RU: "ok", World: "ok", RUMs: 10, WorldMs: 30}
		if sec >= 12 && sec <= 15 {
			x.RUMs = 90 + sec
		}
		if sec >= 14 && sec <= 15 {
			x.WorldMs = 140
		}
		m.observe(x, false)
	}
	if m.SlowCount != 1 || len(m.Slower) != 1 || m.Slower[0].Second != 15 || m.Slower[0].BaseWorld != 30 || len(m.Incidents) != 0 {
		t.Fatal(m)
	}
	m.observe(MonitorTick{Seconds: 30, RU: "ok", World: "ok", RUMs: 100, WorldMs: 200}, false)
	if m.SlowCount != 1 {
		t.Fatal("sleep joined samples")
	}
}
