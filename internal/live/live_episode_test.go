package live

import (
	"encoding/json"
	"testing"
	"time"

	"whynet/rules"
)

func TestLiveEpisodeReplyEvidence(t *testing.T) {
	rs, err := rules.LoadLive()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name        string
		sample      [3]int32
		episodes    int
		link        string
		lost, reply bool
		worst       float64
	}{
		{"quiet", [3]int32{1000, 10000, 15000}, 0, "", false, false, 0},
		{"unmeasured", [3]int32{skipRTT, skipRTT, skipRTT}, 0, "", false, false, 0},
		{"isolated router", [3]int32{90000, 10000, 15000}, 0, "", false, false, 0},
		{"no answer", [3]int32{lostRTT, lostRTT, lostRTT}, 1, Router, true, false, 0},
		{"another link replied in zero ms", [3]int32{0, lostRTT, lostRTT}, 2, CtlRU, true, true, 0},
		{"one loss", [3]int32{1000, lostRTT, 15000}, 1, CtlRU, true, true, 15},
		{"delay", [3]int32{90000, 101000, 112000}, 1, Router, false, true, 112},
	} {
		t.Run(c.name, func(t *testing.T) {
			var router, ru, world [360]int32
			for i := range router {
				router[i], ru[i], world[i] = 1000, 10000, 15000
				if i >= 100 && i < 104 {
					router[i], ru[i], world[i] = c.sample[0], c.sample[1], c.sample[2]
				}
			}
			r := recording{links: []Link{{ID: Router, Kind: "wifi"}, {ID: CtlRU}, {ID: CtlWorld}},
				samples: [][]int32{router[:], ru[:], world[:]}, start: t0, tick: 500 * time.Millisecond}
			plain := analyze(r)
			r.lags = []time.Time{t0.Add(50 * time.Second)}
			marked := analyze(r)
			for _, res := range []Result{plain, marked} {
				if v := rules.Match(rs, res.Facts); v.ID != "live_stable" || res.Total != c.episodes || (res.Facts["live.episode_loss"] == "true") != c.lost {
					t.Fatalf("verdict %q, total %d, facts %v", v.ID, res.Total, res.Facts)
				}
				for _, e := range res.Spikes {
					if e.Seconds != 2 || e.HasReply == c.lost || c.lost && (e.WorstMs != 0 || e.Lost != 4) || !c.lost && (e.WorstMs != 90 || e.Lost != 0) {
						t.Errorf("wrong episode: %+v", e)
					}
				}
			}
			m := marked.Lags[0]
			if m.Spike != (c.episodes > 0) || m.Link != c.link || m.HasReply != c.reply || m.WorstMs != c.worst || m.Lost != c.lost {
				t.Errorf("wrong bookmark: %+v", m)
			}
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			var restored LagMark
			if err := json.Unmarshal(b, &restored); err != nil || restored.HasReply != c.reply || restored.WorstMs != c.worst || restored.Lost != c.lost {
				t.Errorf("JSON lost evidence: %s (%v)", b, err)
			}
		})
	}
}
