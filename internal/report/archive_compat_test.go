package report

import (
	"slices"
	"strings"
	"testing"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

func TestArchiveMonitorAcrossVersions(t *testing.T) {
	// Reduced Russian v2.4.0 export. Monitoring did not yet record slow_count.
	const legacy = "# Поиск обрывов\n\n````json\n" + `{
		"check":{"kind":"monitor","started":"2026-12-01T07:00:00Z",
			"monitor":{"requested_minutes":60,"elapsed_s":300,"samples":150}},
		"verdict":{"id":"watch_quiet"}
	}` + "\n````\n\nОтчёт создан whynet 2.4.0\n"
	parse := func(s string) *Archive {
		t.Helper()
		a, err := ParseArchive([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	en, err := locales.Load("en")
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC)
	r := &inspect.Result{Kind: "monitor", Started: when, Monitor: &live.Monitoring{
		Started: when, Minutes: 60, Seconds: 600, Samples: 300, SlowCount: 2,
	}}
	raw := ToolMarkdown(r, rules.Verdict{ID: "watch_quiet"}, en, true)
	old, recent := parse(legacy), parse(raw)
	// The exporter omits zero, but a file can also contain an explicit zero.
	zero := parse(strings.Replace(raw, `"slow_count": 2`, `"slow_count": 0`, 1))
	wantRow := func(v *ArchiveView, name, left, right string) {
		t.Helper()
		if v.Table == nil || !slices.ContainsFunc(v.Table.Rows, func(row []string) bool {
			return slices.Equal(row, []string{name, left, right})
		}) {
			t.Fatalf("want %q: %q, %q in %+v", name, left, right, v.Table)
		}
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		w := tx.Tools
		spikes := w["archive_watch_spikes"]
		ab := ArchiveTable([2]*Archive{old, recent}, tx)
		ba := ArchiveTable([2]*Archive{recent, old}, tx)
		wantRow(ab, w["archive_samples"], "150", "300")
		wantRow(ba, w["archive_samples"], "300", "150")
		wantRow(ab, spikes, "—", "2")
		wantRow(ba, spikes, "2", "—")
		wantRow(ArchiveTable([2]*Archive{old, zero}, tx), spikes, "—", "0")
		if !slices.Equal(ab.Added, []string{spikes}) || !slices.Equal(ba.Missing, ab.Added) || len(ab.Missing)+len(ba.Added) != 0 {
			t.Errorf("%s: unexpected findings: %+v / %+v", lang, ab, ba)
		}
		if !strings.Contains(ab.Note, w["archive_compare_note"]) || !strings.Contains(ba.Note, w["archive_compare_note"]) ||
			strings.Contains(ab.Note, w["archive_reversed"]) || !strings.Contains(ba.Note, w["archive_reversed"]) {
			t.Errorf("%s: comparison notes: %q / %q", lang, ab.Note, ba.Note)
		}
	}
}
