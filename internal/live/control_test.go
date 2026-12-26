package live

import (
	"testing"
	"time"

	"whynet/rules"
)

func TestControlCoincidence(t *testing.T) {
	rs, _ := rules.LoadLive()
	for _, scenario := range []string{"silent", "alternating", "only-one", "both"} {
		r := synth(240, 2, chainLinks("cable", false), bases, func(id string, n int) float64 {
			switch scenario {
			case "silent":
				if id == CtlWorld {
					return -1
				}
			case "alternating":
				if id == CtlRU && n%10 == 0 || id == CtlWorld && n%10 == 5 {
					return 200
				}
			case "only-one":
				if id == CtlRU && n%10 == 0 {
					return 200
				}
			case "both":
				if (id == CtlRU || id == CtlWorld) && n%10 == 0 {
					return 200
				}
			}
			return 0
		})
		r.lags = []time.Time{r.start.Add(62 * time.Second)}
		res := analyze(r)
		want := "live_partial"
		if scenario == "both" {
			want = "live_isp_network"
		}
		if got := rules.Match(rs, res.Facts).ID; got != want {
			t.Errorf("%s: got %s want %s", scenario, got, want)
		}
		if scenario == "silent" && res.Lags[0].Spike {
			t.Error("silent control caused a spike")
		}
	}
}

// A failed local measurement never proves that the remote endpoint ignored the ping.
func TestUnmeasuredLinkVerdict(t *testing.T) {
	rs, err := rules.LoadLive()
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range chainLinks("wifi", true) {
		r := synth(80, 2, chainLinks("wifi", true), bases, nil)
		for j := range r.samples[i] {
			r.samples[i][j] = skipRTT
		}
		res := analyze(r)
		got := rules.Match(rs, res.Facts).ID
		if point := res.Chart.Series[l.ID].Ms[0]; point != skipRTT {
			t.Errorf("%s: missing measurement rendered as %v", l.ID, point)
		}
		if s := stats(res, l.ID); s.State != "unmeasured" || got != "live_partial" {
			t.Errorf("%s: state %q, sent %d, lost %d, verdict %s", l.ID, s.State, s.Sent, s.Lost, got)
		}
	}
	r := synth(80, 2, chainLinks("wifi", false), bases, nil)
	for i := range r.samples {
		for j := range r.samples[i] {
			r.samples[i][j] = skipRTT
		}
	}
	res := analyze(r)
	wantFacts(t, res, map[string]string{"live.internet": "partial", "live.fake_answers": ""})
	if got := rules.Match(rs, res.Facts).ID; got != "live_partial" {
		t.Fatalf("no working local pings: %s", got)
	}
}
