package main

import (
	"slices"
	"testing"

	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestHealthProxyUncertainWhileOffline(t *testing.T) {
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		a := &App{t: tx, healthRules: rs}
		for _, tc := range []struct {
			name, link, proxy, pac, win, tone string
			findings, actions                 []string
			admin                             bool
		}{
			{"no link", "none", "unknown", "unknown", "unknown", "bad",
				[]string{"health_no_link"}, []string{"flush_dns"}, false},
			{"route failure", "ok", "unknown", "unknown", "unknown", "warn",
				nil, []string{"flush_dns"}, false},
			{"one address answered", "ok", "ok", "unknown", "ok", "warn",
				[]string{"health_proxy_on"}, []string{"flush_dns"}, false},
			{"local proxy refused", "none", "dead", "unknown", "unknown", "bad",
				[]string{"health_no_link", "health_proxy_dead"}, []string{"proxy_enable", "flush_dns"}, false},
			{"missing PAC", "ok", "unknown", "dead", "unknown", "bad",
				[]string{"health_pac_dead"}, []string{"pac_set", "flush_dns"}, false},
			{"local WinHTTP refused", "ok", "unknown", "unknown", "dead", "bad",
				[]string{"health_winhttp_dead"}, []string{"winhttp_set", "flush_dns", "flush_arp"}, true},
		} {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				r := &health.Result{Steps: []probe.Step{
					{ID: "health_proxy", Status: "warn", Facts: map[string]string{
						"health.proxy": tc.proxy, "health.proxy_pac": tc.pac, "health.winhttp": tc.win,
						"health.proxy_server": "127.0.0.1:8081", "health.proxy_pac_url": "https://pac.invalid/test.pac",
						"health.winhttp_server": "127.0.0.1:8082",
					}},
					{ID: "health_adapter", Status: "ok", Facts: map[string]string{"health.adapter": tc.link, "local.net": tc.link}},
				}}
				finds := rules.MatchAll(rs, r.Facts())
				h := &healthState{res: r, finds: finds, plan: a.healthPlan(r, finds)}
				var ids, actions []string
				for _, f := range finds {
					ids = append(ids, f.ID)
				}
				for _, act := range h.plan.Actions {
					actions = append(actions, act.ID)
				}
				if !slices.Equal(ids, tc.findings) || !slices.Equal(actions, tc.actions) {
					t.Errorf("findings %v, plan %v", ids, actions)
				}
				v := a.renderHealth(h)
				if v.Fixable != (len(tc.actions) > 1) || v.Admin != tc.admin || v.Tone != tc.tone ||
					v.Areas[0].Note == "" || v.Areas[0].Note != tx.Health["area_incomplete"] {
					t.Errorf("fixable=%v admin=%v tone=%s note=%q", v.Fixable, v.Admin, v.Tone, v.Areas[0].Note)
				}
			})
		}
	}
}
