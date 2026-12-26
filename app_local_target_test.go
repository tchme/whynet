package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func TestLocalTargetReportNames(t *testing.T) {
	const host, ip = "lab-pc", "203.0.113.15"
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Unix(1700000000, 0).UTC()
		mask := map[string]string{"LAB-PC": "[computer-name]", ip: "203.0.x.x"}
		a := &App{
			t: tx,
			last: &probe.Result{
				Started: start, Input: host + ".local", Host: host + ".local", Mask: mask,
				Steps: []probe.Step{{ID: "local", Status: "ok"}},
			},
			verdict: rules.Verdict{ID: "all_ok"},
			lastLive: &live.Result{
				Started: start, Input: ip, Mask: mask, Server: &probe.Server{IP: netip.MustParseAddr(ip)},
				Links: []live.LinkStats{{Link: live.Link{ID: "router"}, Sent: 10}},
			},
			liveVerdict: rules.Verdict{ID: "live_stable"},
			lastApp: &probe.AppResult{
				Result: probe.Result{Started: start, Input: host + ".exe", Host: host, Mask: mask},
				Exe:    host + ".exe",
			},
			appVerdict: rules.Verdict{ID: "app_ok"},
		}
		for kind, target := range map[string]string{"site": host + ".local", "live": ip, "app": host} {
			t.Run(lang+"/"+kind, func(t *testing.T) {
				for _, hide := range []bool{true, false} {
					md, name := a.report(kind, hide)
					if _, err := report.ParseArchive([]byte(md)); err != nil {
						t.Fatal(err)
					}
					for part, body := range map[string]string{"report": md, "filename": name} {
						if strings.Contains(strings.ToLower(body), target) == hide {
							t.Errorf("%s uses the wrong target (hide=%v)", part, hide)
						}
					}
				}
			})
		}
	}
}
