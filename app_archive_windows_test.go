package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/rules"
)

func TestArchiveLocalFilesAndAtomicSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.history.Path = filepath.Join(dir, "sites.json")
	file := filepath.Join(dir, "отчёт.MD")
	original := &probe.Result{Started: time.Now(), Input: "example.com", Host: "example.com", Steps: []probe.Step{{ID: "dns", Status: "ok"}}}
	a.last = original
	s := report.Markdown(original, rules.Verdict{ID: "all_ok"}, a.t, true)
	if err := os.WriteFile(file, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := a.OpenReports(1, []string{file})
	if err != nil || v.Cards[1] == nil || a.last != original {
		t.Fatal(err)
	}
	saved := a.archives
	for _, bad := range []string{"x.md", `\\fileserver\share\report.md`, file + ":other.md", file + ".txt", filepath.Join(dir, "missing.md")} {
		if _, err := a.OpenReports(0, []string{file, bad}); err == nil || a.archives != saved {
			t.Fatal("atomic open", bad)
		}
	}
	en, err := a.SetLanguage("en")
	if err != nil || en.Archives.Cards[1].Title == v.Cards[1].Title || en.Archives.Cards[1].Preview != v.Cards[1].Preview {
		t.Fatal(err)
	}
	if _, err = a.OpenReports(1, []string{file, file}); err == nil {
		t.Fatal("out of bounds")
	}
	if _, err = a.OpenReports(0, []string{file, file}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ClearReport(1); err != nil || a.archives[1] != nil || a.archives[0] == nil {
		t.Fatal(err)
	}
	if _, err = a.SwapReports(); err != nil || a.archives[0] != nil || a.archives[1] == nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(a.history.Path); !os.IsNotExist(err) {
		t.Fatal("opening wrote history")
	}
}
