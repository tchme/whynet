package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/rules"
)

func TestFollowupUsesOnlyEligibleServers(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	input := &probe.Result{Steps: []probe.Step{{Evidence: map[string]any{"hosts": []*probe.HostCheck{
		{Host: "images.example.org", Result: "slow"}, {Host: "clean.example.org", Result: "ok"}, {Host: "mc.yandex.ru", Result: "slow"}, {Host: "printer.local", Result: "slow"},
	}}}}}
	hosts := a.hostViews(input)
	if len(hosts) != 4 || !hosts[0].Series || hosts[1].Series || hosts[2].Series || hosts[3].Series {
		t.Fatal(hosts)
	}
	program := &probe.AppResult{Servers: []*probe.AppServer{
		{Name: "images.example.org", Port: 443, Stuck: 1}, {Name: "images.example.org", Port: 80, Stuck: 1}, {Name: "printer.local", Port: 443, Stuck: 1}, {Name: "other.example.org", Port: 443, Stuck: 1, Ad: true},
		{Name: "spotifycdn.com", NameFrom: "cert", Port: 443, Stuck: 1},
	}}
	view := a.appView(program, rules.Verdict{ID: "app_flaky"}, nil)
	for i, x := range view.Servers {
		if i == 0 && x.SeriesHost != "images.example.org" || i > 0 && x.SeriesHost != "" {
			t.Fatal(x)
		}
	}
}

func TestToolReportsKeepLastResults(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.ctx = t.Context()
	rs, err := rules.LoadTools()
	if err != nil {
		t.Fatal(err)
	}
	a.tools = map[string]toolResult{}
	for _, r := range []*inspect.Result{
		{Kind: "monitor", Monitor: &live.Monitoring{Started: time.Now(), Samples: 900, Seconds: 900}},
		{Kind: "journal", Journal: &inspect.Journal{Hours: 24}},
		{Kind: "series", Series: &inspect.Series{Host: "example.org", Requested: 10}},
	} {
		r.Facts = map[string]string{"tool": r.Kind}
		a.tools[r.Kind] = toolResult{r, rules.Match(rs, r.Facts)}
	}
	if _, err := a.CheckTool(inspect.Options{Kind: "series", Host: "http://user:pass@example.com", Amount: 30}); err == nil {
		t.Fatal("invalid options accepted")
	}
	a.running = true
	if _, err := a.CheckTool(inspect.Options{Kind: "journal", Amount: 1}); err == nil || !a.running {
		t.Fatal("busy state")
	}
	a.running = false
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	a.ctx = ctx
	if v, err := a.CheckTool(inspect.Options{Kind: "journal", Amount: 1}); err == nil || v != nil || a.running || a.tools["journal"].data.Journal.Hours != 24 {
		t.Fatal("closing window accepted a check")
	}
	a.ctx = t.Context()
	v, err := a.checkTool(inspect.Options{Kind: "journal", Amount: 1}, func(ctx context.Context, done <-chan struct{}) *inspect.Result {
		a.CancelTool()
		if ctx.Err() == nil || done != nil {
			t.Fatal("cancel not delivered")
		}
		return &inspect.Result{Kind: "journal", Journal: &inspect.Journal{Hours: 1}}
	})
	if err != nil || v != nil || a.running || a.toolDone != nil || a.toolCancel != nil || a.tools["journal"].data.Journal.Hours != 24 {
		t.Fatal("cancel replaced journal")
	}
	a.toolDone = make(chan struct{})
	done := a.toolDone
	a.FinishMonitor()
	a.FinishMonitor()
	select {
	case <-done:
	default:
		t.Fatal("monitor not stopped")
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	a.toolCancel = cancel
	a.CancelTool()
	if ctx.Err() == nil {
		t.Fatal("cancel not signalled")
	}
	a.toolCancel = nil
	for _, lang := range []string{"en", "ru"} {
		v, err := a.SetLanguage(lang)
		if err != nil || len(v.Tools) != 3 || v.Info.Tools["mode"] == "" {
			t.Fatal("missing tools", err)
		}
		for k, tr := range a.tools {
			md, name := a.report(k, true)
			if v.Tools[k].Title != a.texts().ToolDiagnoses[tr.verdict.ID].Title || !strings.Contains(md, a.texts().Tools["prompt"]) || !strings.Contains(md, v.Tools[k].Title) || !strings.HasPrefix(name, "whynet-"+k+"-") {
				t.Errorf("%s %s", lang, k)
			}
		}
	}
}
