package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/second"
)

func TestSecondNetworkConsentAndScope(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.ctx = context.Background()
	a.history.Path = filepath.Join(t.TempDir(), "history.json")
	if _, err := a.SetSiteHistory(true); err != nil {
		t.Fatal(err)
	}
	first := siteFixture(false)
	first.Input = first.Host
	a.finishSite(first)
	current := siteFixture(true)
	current.Input = first.Host
	current.Started = first.Started.Add(time.Minute)
	v := a.finishSite(current)
	if v.Provider != "" || v.Remote != "" {
		t.Fatal("enabled by default")
	}
	if _, err := a.SecondNetwork(current.Host, "example.org"); err == nil {
		t.Fatal("disabled request")
	}
	a.statusFeed = second.Configure("https://example.org/status.json")
	v = a.view(current, a.verdict)
	if v.Provider != "example.org" || v.Remote != "" {
		t.Fatal("unexpected automatic result")
	}
	before, err := os.ReadFile(a.history.Path)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	get := func(_ context.Context, h string) (second.Observation, error) {
		count++
		return second.Observation{Host: h, Outcome: "reply", Code: 403, Ms: 421, At: time.Unix(1700000000, 0)}, nil
	}
	if _, err := a.checkSecond("other.example.org", v.Provider, get); err == nil {
		t.Fatal("stale site")
	}
	if _, err := a.checkSecond(current.Host, "other.example.org", get); err == nil {
		t.Fatal("wrong provider")
	}
	a.running = true
	if _, err := a.checkSecond(current.Host, v.Provider, get); err == nil {
		t.Fatal("busy")
	}
	a.running = false
	if count != 0 {
		t.Fatal("fetched before confirmation")
	}
	text, err := a.checkSecond(current.Host, v.Provider, get)
	if err != nil || count != 1 || !strings.Contains(text, "403") || !strings.Contains(text, "421") || !strings.Contains(text, "UTC") {
		t.Fatal(text, err)
	}
	if a.verdict.ID != "content_stall" || a.last != current {
		t.Fatal("local verdict changed")
	}
	if view, err := a.CompareSuccessful(); err != nil || view.Remote != text {
		t.Fatal("lost while comparing", err)
	}
	md, err := a.Report("site", true)
	if err != nil || !strings.Contains(md, text) || !strings.Contains(md, `"second_network":`) || strings.Contains(md, "status.json") {
		t.Fatal("second network report")
	}
	after, err := os.ReadFile(a.history.Path)
	if err != nil || string(after) != string(before) {
		t.Fatal("changed history")
	}
	v = a.finishSite(siteFixture(false))
	if md, _ = a.Report("site", true); v.Remote != "" || strings.Contains(md, `"second_network":`) {
		t.Fatal("carried over to next result")
	}
	for cause, key := range map[error]string{second.ErrStale: "second_stale", second.ErrMissing: "second_missing", errors.New("private"): "second_unavailable"} {
		_, err := a.checkSecond(v.Host, v.Provider, func(context.Context, string) (second.Observation, error) { return second.Observation{}, cause })
		if err == nil || err.Error() != a.t.UI[key] || a.remote != nil {
			t.Fatal(err, key)
		}
	}
}
