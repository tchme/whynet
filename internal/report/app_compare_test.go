package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestAppComparison(t *testing.T) {
	r := &probe.AppResult{Result: probe.Result{Started: time.Unix(7000, 0), Host: "Steam"}, Exe: "steam.exe", Seconds: 20,
		Activity: &probe.AppActivity{Profile: "steam", Steam: &probe.SteamActivity{Logs: 2}, Samples: []probe.AppSample{{CPU: 110, Thread: 78, Window: "ok", WindowMs: 17}}},
		Servers:  []*probe.AppServer{{IP: "203.0.113.8", Port: 443, Name: "baseline.invalid", Conns: 2}}}
	base := SummarizeApp(r)
	if base.WaitMs != -1 || base.WebErrors != 0 || base.WindowMs != 17 || base.Checks != 1 || base.Thread != 78 {
		t.Fatalf("reference %+v", base)
	}
	r.Activity.Steam.LogGap = true
	r.Activity.Samples = []probe.AppSample{{Window: "timeout", CPU: -1, Thread: -1}}
	r.Servers[0].Name = "current.invalid"
	r.Servers[0].WaitMs = 3820
	after := SummarizeApp(r)
	if after.WaitMs != 3820 || after.WebErrors != -1 || after.WindowMs != -1 || after.Timeouts != 1 || after.Thread != -1 {
		t.Fatalf("current %+v", after)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		v := rules.Verdict{ID: "app_ok"}
		md := AppWithComparison(r, v, tx, true, &base)
		for _, s := range []string{tx.App["cmp_normal"], tx.App["cmp_slow"], "3820", "78%", "1 / 1", `"previous":`} {
			if s == "" || !strings.Contains(md, s) {
				t.Fatalf("missing %q", s)
			}
		}
		if strings.Contains(md, "baseline.invalid") || strings.Contains(AppMarkdown(r, v, tx, true), `"previous":`) {
			t.Fatal("reference leaked")
		}
		old := base
		old.WaitMs = 320
		newer := after
		newer.Thread = 45
		seen := map[string]string{}
		for _, x := range CompareApp(old, newer, tx).Rows {
			seen[x.Label] = x.After
		}
		if !strings.Contains(seen[tx.App["cmp_wait"]], "+3500 ") || !strings.Contains(seen[tx.App["cmp_thread"]], "-33 "+tx.App["cmp_points"]) || seen[tx.App["cmp_web"]] != "—" {
			t.Fatalf("invalid comparison changes %v", seen)
		}
	}
}
