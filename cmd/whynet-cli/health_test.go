package main

import (
	"strings"
	"testing"

	"whynet/internal/health"
	"whynet/internal/inspect"
	"whynet/internal/probe"
	"whynet/locales"
)

func TestHealthTrafficRequiresExplicitStandaloneCheck(t *testing.T) {
	for _, args := range []struct {
		flags string
		n     int
		ok    bool
	}{
		{"health traffic", 0, true}, {"health json save no-hide traffic lang", 0, true},
		{"traffic", 0, false}, {"traffic health monitor", 0, false}, {"health traffic", 1, false},
		{"health traffic app", 0, false}, {"health traffic live", 0, false}, {"health events traffic", 0, false},
		{"health traffic correlate", 0, false}, {"health traffic udp", 0, false},
	} {
		set := map[string]bool{}
		for _, k := range strings.Fields(args.flags) {
			set[k] = true
		}
		if got := validHealthArgs(set, args.n); got != args.ok {
			t.Error(args, got)
		}
	}
}

func TestHealthCLIIncludesIndividualAttempts(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		s := probe.Step{ID: "health_cdn", Status: "warn", Facts: map[string]string{"health.cdn_standins": "1"}, Evidence: map[string]any{
			"assets": []inspect.CDNSample{
				{Host: "shared.fastly.steamstatic.com", Kind: "cover", Attempts: []inspect.Attempt{{Stage: "tls"}, {Stage: "ok", Status: 206, TotalMs: 56}}},
				{Host: "cdnjs.cloudflare.com", Kind: "script", Attempts: []inspect.Attempt{{Stage: "standin"}}},
			},
		}}
		var out strings.Builder
		writeHealthText(&out, tx, &health.Result{Steps: []probe.Step{s}}, nil)
		for _, want := range []string{tx.Steps[s.ID].Name, tx.Health["n_standin"], tx.Tools["stage_tls"], "shared.fastly.steamstatic.com", "206", "56 " + tx.Report["ms"]} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("missing %q in %s", want, out.String())
			}
		}
	}
}

func TestHealthTextDoesNotCallAnIncompleteCheckHealthy(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	res := &health.Result{Steps: []probe.Step{{ID: "health_hosts", Status: "error"}}}
	var out strings.Builder
	writeHealthText(&out, tx, res, nil)
	if got := out.String(); !strings.Contains(got, tx.Health["head_incomplete"]) || !strings.Contains(got, tx.Steps["health_hosts"].Name) || strings.Contains(got, tx.Health["head_ok"]) {
		t.Errorf("incomplete check output: %s", got)
	}
}
