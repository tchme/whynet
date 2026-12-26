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

// A recording that broke off saw less, so its fewer stalls are no improvement: no stalls row.
func TestCompareSkipsCutFrames(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	link := []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, State: "stable", Median: 15, Worst: 22, Sent: 60}}
	before := live.Result{Links: link, Frames: &live.FramesSummary{StallsTotal: 9}}
	after := live.Result{Links: link, Frames: &live.FramesSummary{StallsTotal: 2}}
	if c := a.compare(&before, &after); c == nil || len(c.Rows) != 5 {
		t.Fatalf("whole recordings: %+v", c)
	}
	after.Frames.EndS = 300
	if c := a.compare(&before, &after); c == nil || len(c.Rows) != 4 {
		t.Fatalf("a cut recording kept the stalls row: %+v", c)
	}
}

func TestUnmeasuredLinkComparison(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	missing := live.Result{Links: []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, State: "unmeasured"}}}
	real := live.Result{Links: []live.LinkStats{{Link: live.Link{ID: live.CtlRU}, State: "unstable", Sent: 20, Lost: 1, Events: 4, LossPct: 5}}}
	for _, c := range []*CompareView{a.compare(&missing, &real), a.compare(&real, &missing)} {
		if c == nil || len(c.Rows) != 4 {
			t.Fatal("expected network comparison")
		}
		for _, row := range c.Rows {
			if row.Better || row.Worse || (row.Before == "—") == (row.After == "—") {
				t.Errorf("compared a missing measurement: %+v", row)
			}
		}
	}
}
