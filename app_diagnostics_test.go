package main

import (
	"testing"

	"whynet/internal/live"
	"whynet/internal/probe"
)

// A bad combination must never start a helper, contact a CDN, enter the
// tray, or replace the last usable comparison or load result.
func TestDiagnosticOptions(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.ctx = t.Context()
	last := &probe.AppResult{Exe: "discord.exe"}
	load := &live.LoadResult{Budget: 16}
	a.lastApp, a.lastLoad = last, load
	for _, c := range []struct {
		exe     string
		opt     AppOptions
		message string
	}{
		{"steam.exe", AppOptions{Compare: true}, "compare_missing"},
		{"steam.exe", AppOptions{Watch: true, UDP: true}, "watch_tcp"},
		{"steam.exe", AppOptions{Timeline: true}, "timeline_invalid"},
		{"steam.exe", AppOptions{Timeline: true, Watch: true, GameID: "43"}, "timeline_invalid"},
		{"steam.exe", AppOptions{Download: true, Watch: true}, "download_invalid"},
		{"steam.exe", AppOptions{Download: true, GameID: "43"}, "download_invalid"},
		{"discord.exe", AppOptions{Download: true, UDP: true}, "download_invalid"},
		{"steam.exe", AppOptions{GameID: "../1"}, "game_invalid"},
		{"steam.exe", AppOptions{Online: true}, "game_invalid"},
		{"discord.exe", AppOptions{GameID: "123", Online: true}, "game_invalid"},
	} {
		view, err := a.RecordApp(c.exe, c.opt)
		if view != nil || err == nil || err.Error() != a.t.App[c.message] {
			t.Fatalf("options %+v: %v", c.opt, err)
		}
		if a.running || a.appCancel != nil || a.appDone != nil || a.appMarks != nil || a.lastApp != last {
			t.Fatal("invalid options left a capture or changed the reference")
		}
	}
	for _, budget := range []int{0, -16, 1, 17, 128, 512} {
		if view, err := a.CheckLoad(budget); err == nil || err.Error() != a.t.Live["load_bad_limit"] || view != nil {
			t.Fatal("accepted invalid load budget", budget)
		}
	}
	a.running = true
	if _, err := a.CheckLoad(64); err == nil || err.Error() != a.t.UI["busy"] {
		t.Fatal("load started during another check")
	}
	if a.loadCancel != nil || a.lastLoad != load || !a.running {
		t.Fatal("load request changed another session")
	}
}
