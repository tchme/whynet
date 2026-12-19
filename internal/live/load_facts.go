package live

// A change requires evidence in both phases. A non-responsive gateway is
// common. A missing measurement must never turn into a zero ms change.
func (p *LoadPings) Enough() bool {
	return p != nil && p.Median >= 0 && len(p.Samples)-p.Lost >= 5 && p.Lost*5 < len(p.Samples)
}

func loadFacts(phases []LoadPhase) map[string]string {
	f := map[string]string{}
	if len(phases) != 3 || phases[0].State != "ok" {
		return f
	}
	base := phases[0].Pings
	controls := []string{CtlRU, CtlWorld}
	if base[CtlRU].Enough() && base[CtlWorld].Enough() && base[CtlRU].Median < 1 && base[CtlWorld].Median < 1 {
		f["load.local_answers"] = "true"
	}
	for _, stage := range phases[1:] {
		if stage.State != "ok" {
			continue
		}
		key := "load." + stage.Name
		count, rises := 0, 0
		for _, id := range controls {
			old, cur := base[id], stage.Pings[id]
			if !old.Enough() || old.Median < 1 || cur == nil {
				continue
			}
			if !cur.Enough() {
				if len(cur.Samples) >= 5 && cur.Lost*5 >= len(cur.Samples) {
					f["load.loss"] = "true"
				}
				continue
			}
			if cur.Median < 1 {
				continue
			}
			count++
			if cur.Median-old.Median >= 25 {
				rises++
			}
		}
		if count == 2 {
			switch rises {
			case 2:
				f[key] = "higher"
			case 1:
				f[key] = "mixed"
			default:
				f[key] = "similar"
			}
		}
		if old, cur := base[Router], stage.Pings[Router]; old.Enough() && cur.Enough() && cur.Median-old.Median >= 10 {
			f[key+"_router"] = "higher"
		}
	}
	return f
}
