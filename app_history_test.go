package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
)

func TestHistoryComparison(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.history.Path = filepath.Join(t.TempDir(), "sites.json")
	if _, err := a.SetSiteHistory(true); err != nil {
		t.Fatal(err)
	}
	first := siteFixture(false)
	first.Input = "example.com/page"
	if v := a.finishSite(first); v.CanCompareSaved || len(v.History.Visits) != 1 {
		t.Fatal(v.History)
	}
	current := siteFixture(true)
	current.Input = first.Input
	current.Started = first.Started.Add(time.Hour)
	v := a.finishSite(current)
	if !v.CanCompareSaved || v.Compare != nil || len(v.History.Visits) != 2 || v.History.Visits[0].HTTPms != 204 {
		t.Fatal(v)
	}
	v, err = a.CompareSuccessful()
	if err != nil || len(v.Compare) == 0 || len(v.History.Visits) != 2 || !strings.Contains(v.CompareNote, a.t.UI["compare_saved_note"]) {
		t.Fatal(err, v)
	}
	if md, err := a.Report("site", true); err != nil || !strings.Contains(md, a.t.UI["compare_saved_note"]) || !strings.Contains(md, `"saved": true`) {
		t.Fatal("saved comparison missing")
	}
	if _, err := a.ClearSiteHistory(); err != nil {
		t.Fatal(err)
	}
	if md, _ := a.Report("site", true); strings.Contains(md, `"previous":`) {
		t.Fatal("cleared history still exported")
	}
	if _, err := a.CompareSuccessful(); err == nil {
		t.Fatal("cleared history still available")
	}
	if v = a.finishSite(siteFixture(false)); !v.NotRecorded || len(v.History.Visits) != 0 {
		t.Fatal("recorded query")
	}
	private := siteFixture(false)
	private.Input, private.Interactive = "example.com", true
	private.Steps = nil // browser step unavailable
	if v = a.finishSite(private); !v.NotRecorded || len(v.History.Visits) != 0 {
		t.Fatal("recorded interactive check")
	}
	if err := os.WriteFile(a.history.Path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if v = a.finishSite(current); v.History.Error == "" || v.Verdict.ID != "content_stall" {
		t.Fatal("storage failure disrupted verdict")
	}
}

func TestSavedCheckRequiresCompleteLoad(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.history.Path = filepath.Join(t.TempDir(), "sites.json")
	if _, err := a.SetSiteHistory(true); err != nil {
		t.Fatal(err)
	}
	first := siteFixture(false)
	first.Input = "example.com"
	first.Steps[5].Evidence["browser"] = probe.BrowserResult{Status: "ok", DomMs: 25}
	a.finishSite(first)
	second := siteFixture(false)
	second.Input = first.Input
	second.Started = first.Started.Add(time.Minute)
	if v := a.finishSite(second); v.CanCompareSaved {
		t.Fatal("selected missing load event as successful")
	}
}
