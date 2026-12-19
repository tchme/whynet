package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/health"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/internal/second"
	"whynet/rules"
)

func TestLanguageKeepsResultsAndHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.history.Path = filepath.Join(dir, "sites.json")
	if _, err := a.SetSiteHistory(true); err != nil {
		t.Fatal(err)
	}
	first := siteFixture(false)
	first.Input = first.Host
	a.finishSite(first)
	last := siteFixture(true)
	last.Input = last.Host
	last.Started = first.Started.Add(time.Hour)
	ru := a.finishSite(last)
	if _, err := a.CompareSuccessful(); err != nil {
		t.Fatal(err)
	}
	a.remote = &second.Observation{Host: last.Host, At: last.Started, Code: 200, Outcome: "reply"}
	data, err := os.ReadFile(a.history.Path)
	if err != nil {
		t.Fatal(err)
	}
	a.lastLive = &live.Result{Links: []live.LinkStats{{Link: live.Link{ID: live.Router}}}, Facts: map[string]string{"live.seconds": "120"}, Seconds: 120}
	a.liveVerdict = rules.Verdict{ID: "live_stable", Confidence: "high"}
	a.lastLoad = &live.LoadResult{Budget: 16, Phases: []live.LoadPhase{{Name: "idle", State: "ok"}, {Name: "download", State: "short", Bytes: 8 << 20}}}
	a.loadVerdict = rules.Verdict{ID: "load_partial", Confidence: "likely"}
	a.lastApp = &probe.AppResult{Result: probe.Result{Host: "fixture.exe"}, Activity: &probe.AppActivity{
		Artwork: &probe.SteamArtwork{Icon: probe.SteamImage{Before: "missing", State: "ok"}, Hero: probe.SteamImage{Before: "unknown", State: "unknown"}},
		Modules: []string{"Millennium"}, Marks: []probe.AppMark{{AtS: 12.4, CPU: 132, Thread: 91, ThreadNumber: 2, Samples: 1, WindowChecks: 1}},
	}}
	ref := report.SummarizeApp(a.lastApp)
	a.prevApp = &ref
	a.appVerdict = rules.Verdict{ID: "app_no_traffic", Confidence: "likely"}
	a.lastSites = &probe.SitesResult{Sites: []probe.SiteCheck{{Host: last.Host, Zone: "world"}}, Result: probe.Result{Steps: []probe.Step{{ID: "local"}}}}
	a.sitesVerdict = rules.Verdict{ID: "sites_ok", Confidence: "high"}
	a.health = &healthState{res: &health.Result{}}
	a.health.plan.Journal = "unchanged"
	a.health.display.mode = "undo"
	en, err := a.SetLanguage("en")
	if err != nil {
		t.Fatal(err)
	}
	if en.Site.Verdict.ID != ru.Verdict.ID || en.Site.Verdict.Title != "A download stalled" || en.Site.Host != ru.Host || !strings.Contains(en.Site.Remote, "HTTP 200") || len(en.Site.Compare) == 0 || len(en.Info.History.Visits) != 2 {
		t.Fatal("translated site result lost context")
	}
	if en.Live.Verdict.Title != "The network is steady" || en.Program.Verdict.Title != "No internet connections over TCP" || en.Sites.Verdict.Title != "Popular sites responded" || en.Health.Head != en.Info.Health["undo_unconfirmed"] || a.health.plan.Journal != "unchanged" {
		t.Fatal("translated results changed")
	}
	if v := en.Program.Activity; v == nil || len(v.Marks) != 1 || v.Marks[0].Time != "00:12.4" || !strings.Contains(v.Marks[0].Load, "#2") || !strings.Contains(v.Modules, "Millennium") {
		t.Fatal("translation lost app measurements")
	}
	if en.Load == nil || en.Load.Title != a.texts().LoadDiagnoses["load_partial"].Title || len(en.Load.Rows) != 2 || !en.Load.Rows[1].Warning ||
		en.Program.Comparison == nil || len(en.Program.Comparison.Rows) < 2 || en.Program.Activity.Artwork[0].Label != "Icon" {
		t.Fatal("translation lost load, artwork or comparison")
	}
	for _, mode := range []string{"site", "sites", "app", "live", "load", "health"} {
		md, err := a.Report(mode, true)
		if err != nil || !strings.Contains(md, "Answer in English.") {
			t.Errorf("%s report missing English prompt: %v", mode, err)
		}
	}
	if _, err := a.SetLanguage("zz"); err == nil || a.texts().Language != "en" {
		t.Fatal("unsupported locale")
	}
	a.running = true
	if _, err := a.SetLanguage("ru"); err == nil || a.texts().Language != "en" {
		t.Fatal("changed while busy")
	}
	a.running = false
	back, err := a.SetLanguage("ru")
	if err != nil || back.Site.Verdict != ru.Verdict || !strings.Contains(back.Site.CompareNote, a.t.UI["compare_saved_note"]) || a.last != last {
		t.Fatal("did not preserve site result", err)
	}
	if after, err := os.ReadFile(a.history.Path); err != nil || string(after) != string(data) {
		t.Fatal("language change wrote history", err)
	}
	if v := back.Program.Activity; v == nil || len(v.Marks) != 1 || v.Marks[0].Time != "00:12,4" || !strings.Contains(v.Marks[0].Load, "поток") {
		t.Fatal("returning to Russian lost app measurements")
	}
	if back.Load == nil || back.Load.Title == en.Load.Title || !strings.Contains(back.Load.Rows[1].Info, "8,00") ||
		back.Program.Comparison == nil || back.Program.Comparison.Rows[0].Label == en.Program.Comparison.Rows[0].Label || back.Program.Activity.Artwork[0].Label != "Иконка" {
		t.Fatal("restoring language lost load, comparison or artwork")
	}
	a.lastLive = &live.Result{}
	a.lastSites = &probe.SitesResult{}
	if _, err := a.SetLanguage("en"); err != nil {
		t.Fatal("empty partial results", err)
	}
}
