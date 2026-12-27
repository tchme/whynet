package live

import (
	"testing"
	"time"

	"whynet/rules"
)

func TestRouterJitterWithIndependentControls(t *testing.T) {
	rs, err := rules.LoadLive()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, kind     string
		peak           int32
		controls, want string
		own, episodes  int
	}{
		{"flat", "wifi", 1, "flat", "live_stable", 0, 0},
		{"25", "wifi", 25, "flat", "live_stable", 0, 0},
		{"90", "wifi", 90, "flat", "live_stable", 0, 0},
		{"25both", "wifi", 25, "spikes", "live_wifi", 0, 72},
		{"90both", "wifi", 90, "spikes", "live_wifi", 36, 36},
		{"shared delay", "wifi", 25, "delay", "live_wifi", 0, 0},
		{"different ticks", "wifi", 25, "offset", "live_isp_network", 0, 72},
		{"one overlap", "wifi", 25, "once", "live_stable", 0, 0},
		{"exactly five percent", "wifi", 25, "18 delays", "live_stable", 0, 0},
		{"over five percent", "wifi", 25, "19 delays", "live_wifi", 0, 0},
		{"one control present", "wifi", 90, "single", "live_partial", 0, 36},
		{"one control spikes", "wifi", 90, "one", "live_partial", 0, 36},
		{"one control jumps", "wifi", 25, "one", "live_partial", 0, 36},
		{"silent control", "wifi", 25, "silent", "live_partial", 0, 0},
		{"missing delays", "wifi", 25, "missing", "live_partial", 0, 0},
		{"missing at peaks", "wifi", 90, "missing", "live_partial", 0, 0},
		{"single missed delay", "wifi", 25, "gap", "live_stable", 0, 0},
		{"single missed spike", "wifi", 90, "gap", "live_stable", 0, 0},
		{"partial coverage", "wifi", 90, "half", "live_wifi", 18, 18},
		{"real timeouts", "wifi", 90, "loss", "live_wifi", 36, 36},
		{"cable", "cable", 25, "flat", "live_stable", 0, 0},
		{"cable shared", "cable", 25, "spikes", "live_lan", 0, 72},
	} {
		t.Run(c.name, func(t *testing.T) {
			var router, ru, world [360]int32
			for i := range router {
				router[i], ru[i], world[i] = 1000, 10000, 15000
				if c.controls == "silent" {
					world[i] = lostRTT
				}
				if c.controls == "offset" && i%10 == 5 {
					ru[i], world[i] = 100000, 110000
				}
				if i%10 != 0 {
					continue
				}
				router[i] = c.peak * 1000
				switch c.controls {
				case "spikes":
					ru[i], world[i] = 100000, 110000
				case "delay":
					ru[i], world[i] = 34000, 39000
				case "one", "single":
					ru[i] = 100000
				case "once", "18 delays", "19 delays":
					if i == 0 || c.controls == "18 delays" && i < 180 || c.controls == "19 delays" && i < 190 {
						ru[i], world[i] = 34000, 39000
					}
				case "gap":
					if i == 0 {
						ru[i], world[i] = skipRTT, skipRTT
					}
				case "missing", "half":
					ru[i], world[i] = skipRTT, skipRTT
					if c.controls == "half" && i%20 == 0 {
						ru[i], world[i] = 100000, 110000
					}
				case "loss":
					ru[i], world[i] = lostRTT, lostRTT
				}
			}
			r := recording{
				links:   []Link{{ID: Router, Kind: c.kind}, {ID: CtlRU}, {ID: CtlWorld}},
				samples: [][]int32{router[:], ru[:], world[:]}, start: t0, tick: 500 * time.Millisecond,
			}
			if c.controls == "single" {
				r.links, r.samples = r.links[:2], r.samples[:2]
			}
			res := analyze(r)
			s := stats(res, Router)
			got := rules.Match(rs, res.Facts).ID
			t.Logf("verdict=%s sent=%d lost=%d own=%d episodes=%d median=%g p95=%g", got, s.Sent, s.Lost, s.Own, res.Total, s.Median, s.P95)
			if got != c.want || s.Own != c.own || res.Total != c.episodes {
				t.Errorf("want %s, %d own spikes, %d episodes", c.want, c.own, c.episodes)
			}
			if wantUnstable := c.want == "live_wifi" || c.want == "live_lan"; (s.State == "unstable") != wantUnstable {
				t.Errorf("router state = %s, want unstable=%t", s.State, wantUnstable)
			}
			if s.Sent != len(router) || s.Lost != 0 || s.Median != 1 || s.P95 != float64(c.peak) || res.Chart.Series[Router].Ms[0] != float64(c.peak) {
				t.Errorf("router measurements changed: %+v", s)
			}
		})
	}
}
