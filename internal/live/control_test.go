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
