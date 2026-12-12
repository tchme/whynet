package main

import (
	"testing"

	"whynet/internal/live"
)

func TestSilentLinkComparison(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	before := live.Result{Links: []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, State: "stable", Median: 15, Worst: 22, Sent: 60}}}
	after := live.Result{Links: []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, State: "silent", Sent: 60, Lost: 60, LossPct: 100}}}
	c := a.compare(&before, &after)
	if c == nil {
		t.Fatal("missing comparison")
	}
	for _, row := range c.Rows[:2] {
		if row.Better || row.Worse || row.After != "—" {
			t.Errorf("unmeasured latency: %+v", row)
		}
	}
	if !c.Rows[3].Worse {
		t.Error("loss increase missing")
	}
}
