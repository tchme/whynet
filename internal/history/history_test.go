package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/localfile"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/rules"
)

func sample(n int) (*probe.Result, report.SiteSummary) {
	r := &probe.Result{Host: "example.com", Input: "https://example.com/private-route", Started: time.Unix(1700000000+int64(n), 0),
		Steps: []probe.Step{{ID: "http", Status: "ok", Facts: map[string]string{"http.status": "200", "private": "raw-fact"}, Evidence: map[string]any{"cookie": "raw-header"}},
			{ID: "browser", Status: "ok", Evidence: map[string]any{"browser": probe.BrowserResult{Status: "ok", LoadMs: 200, Title: "private-title"}}}}}
	return r, report.SummarizeSite(r, rules.Verdict{ID: "all_ok", Confidence: "high"})
}

func TestOptInAndPrivacy(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "history", "sites.json")}
	r, summary := sample(1)
	if d, e := s.Record(r, summary); e != nil || d.Enabled || len(d.Entries) > 0 {
		t.Fatal(e, d)
	}
	if _, err := os.Stat(filepath.Dir(s.Path)); !os.IsNotExist(err) {
		t.Fatal("disabled store touched disk")
	}
	if _, err := s.Enable(true); err != nil {
		t.Fatal(err)
	}
	if d, e := s.Record(r, summary); e != nil || len(d.Entries) != 1 {
		t.Fatal(e, d)
	}
	for _, url := range []string{"example.com/?token=private", "https://user:pass@example.com/", "example.com/a#secret"} {
		r.Input = url
		if d, e := s.Record(r, summary); e != nil || len(d.Entries) != 1 || d.Success(r) != nil {
			t.Fatal(url, d, e)
		}
	}
	r, summary = sample(2)
	summary.Visible = true
	if d, e := s.Record(r, summary); e != nil || len(d.Entries) != 1 {
		t.Fatal(e, d)
	}
	summary.Visible = false
	summary.HAR = true
	if d, e := s.Record(r, summary); e != nil || len(d.Entries) != 1 {
		t.Fatal(e, d)
	}
	file, err := os.ReadFile(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"raw-header", "raw-fact", "private", "user:pass", "secret"} {
		if strings.Contains(string(file), secret) {
			t.Errorf("saved %s", secret)
		}
	}
	if Page("EXAMPLE.COM:443/private-route") != Page("https://example.com/private-route") || Page("example.com/b") == Page("example.com/a") {
		t.Fatal("page identity")
	}
}

func TestHistoryBoundAndConcurrentWindows(t *testing.T) {
	a := Store{Path: filepath.Join(t.TempDir(), "sites.json")}
	b := Store{Path: a.Path}
	if _, err := a.Enable(true); err != nil {
		t.Fatal(err)
	}
	for i := range MaxEntries + 1 {
		r, s := sample(i)
		if _, err := a.Record(r, s); err != nil {
			t.Fatal(err)
		}
	}
	d, err := b.Read()
	if err != nil || len(d.Entries) != MaxEntries {
		t.Fatal(err)
	}
	r, _ := sample(MaxEntries)
	if prev := d.Success(r); prev == nil || !prev.Started.Equal(r.Started.Add(-time.Second)) {
		t.Fatal("did not skip current run")
	}
	r.Input = "example.com/other"
	if d.Success(r) != nil {
		t.Fatal("compared a different page")
	}
	if _, err := b.Favorite("example.com", true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Enable(false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Clear(); err != nil {
		t.Fatal(err)
	}
	r, s := sample(MaxEntries + 1)
	d, err = a.Record(r, s)
	if err != nil || d.Enabled || len(d.Entries) != 0 || len(d.Favorites) != 1 || d.Favorites[0] != "example.com" {
		t.Fatal(d, err)
	}
	if d, err = a.Favorite("example.com", false); err != nil || len(d.Favorites) != 0 {
		t.Fatal(d, err)
	}
	release, err := localfile.Lock(a.Path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Enable(true)
	release()
	if err == nil {
		t.Fatal("missed lock contention")
	}
	if d, err = b.Read(); err != nil || d.Enabled {
		t.Fatal(d, err)
	}
}

func TestBadHistoryNotReplaced(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sites.json")}
	for _, bad := range []string{"{", `{"version":2}`, `{"version":1,"favorites":["example.com?token=xx"]}`, strings.Repeat("x", maxBytes+1)} {
		if err := os.WriteFile(s.Path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Enable(true); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(s.Path); err != nil || string(b) != bad {
			t.Fatal("overwrote bad history")
		}
	}
}

func TestFavoritesOnlyContainDomains(t *testing.T) {
	s := Store{Path: filepath.Join(t.TempDir(), "sites.json")}
	for _, h := range []string{"example.com/path", "foo", "https://x.example", "x.example?token=1", "example.com:5000"} {
		if _, err := s.Favorite(h, true); !errors.Is(err, ErrInvalid) {
			t.Error(h, err)
		}
	}
	for i := range MaxFavorites {
		if _, err := s.Favorite(fmt.Sprintf("test%d.example.org", i), true); err != nil {
			t.Fatal(err)
		}
	}
	if d, err := s.Favorite("test0.example.org", true); err != nil || len(d.Favorites) != MaxFavorites || d.Enabled {
		t.Fatal(d, err)
	}
	if _, err := s.Favorite("full.example.org", true); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}
