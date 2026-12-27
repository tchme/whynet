package live

import "testing"

func TestRecoveryAfterUnknownSample(t *testing.T) {
	loss := MonitorTick{Seconds: 1, Router: "ok", RU: "miss", World: "miss"}
	gap := MonitorTick{Seconds: 2, RU: "unknown", World: "unknown"}
	reply := MonitorTick{Seconds: 3, RU: "ok", World: "ok"}
	for _, tc := range []struct {
		name           string
		ticks          []MonitorTick
		restored, gaps int
	}{
		{"next tick", []MonitorTick{{Seconds: 2, RU: "ok", World: "unknown"}}, 2, 0},
		{"one unavailable", []MonitorTick{gap, reply, {Seconds: 4, RU: "ok"}}, 3, 0},
		{"one control skipped", []MonitorTick{{Seconds: 2, RU: "miss", World: "unknown"}, {Seconds: 3, RU: "unknown", World: "ok"}}, 3, 0},
		{"missing tick", []MonitorTick{reply}, 3, 0},
		{"end of recording", []MonitorTick{gap}, 0, 0},
		{"no reply", []MonitorTick{gap, {Seconds: 3, RU: "unknown", World: "miss", DNS: "ok"}}, 0, 0},
		{"repeated unknown", []MonitorTick{gap, {Seconds: 3, RU: "unknown", World: "unknown"}, {Seconds: 4, RU: "ok"}}, 0, 0},
		{"late reply", []MonitorTick{gap, {Seconds: 4, World: "ok"}}, 0, 0},
		{"sampling gap", []MonitorTick{{Seconds: 4, World: "ok"}}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m monitorTracker
			m.observe(loss, false)
			for _, tick := range tc.ticks {
				m.observe(tick, false)
			}
			if len(m.Incidents) != 1 || m.Gaps != tc.gaps {
				t.Fatal(m.Incidents, m.Gaps)
			}
			i := m.Incidents[0]
			if i.Checks != 1 || i.Last != 1 || i.RU.Misses != 1 || i.World.Misses != 1 || i.Router.Replies != 1 {
				t.Fatal("an unobserved tick counted as a failure", i)
			}
			if tc.restored == 0 && i.Restored != nil || tc.restored != 0 && (i.Restored == nil || *i.Restored != tc.restored) {
				t.Errorf("want recovery at %d (0 for none), got %+v", tc.restored, i)
			}
		})
	}
	t.Run("separate DNS failure on recovery", func(t *testing.T) {
		var m monitorTracker
		reply.DNS = "miss"
		for _, x := range []MonitorTick{loss, gap, reply, {Seconds: 4, RU: "ok", World: "ok", DNS: "ok"}} {
			m.observe(x, false)
		}
		if len(m.Incidents) != 2 || m.Incidents[0].Restored == nil || *m.Incidents[0].Restored != 3 ||
			m.Incidents[1].Kind != "dns" || m.Incidents[1].Start != 3 || m.Incidents[1].Restored == nil || *m.Incidents[1].Restored != 4 {
			t.Fatal(m.Incidents)
		}
	})
	for _, missing := range []bool{false, true} {
		var m monitorTracker
		m.observe(loss, false)
		if !missing {
			m.observe(gap, false)
		}
		m.observe(MonitorTick{Seconds: 3, RU: "miss", World: "miss"}, false)
		m.observe(MonitorTick{Seconds: 4, RU: "ok", World: "miss"}, false)
		if len(m.Incidents) != 2 || m.Incidents[0].Last != 1 || m.Incidents[0].Restored != nil ||
			m.Incidents[1].Start != 3 || m.Incidents[1].Restored == nil || *m.Incidents[1].Restored != 4 {
			t.Errorf("joined separate losses (missing tick %v): %+v", missing, m.Incidents)
		}
	}
}
