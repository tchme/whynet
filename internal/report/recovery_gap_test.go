package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

func TestMonitorRecoveryEvidence(t *testing.T) {
	start := time.Date(2026, 12, 27, 23, 59, 57, 0, time.UTC)
	recovered := 4
	m := &live.Monitoring{Started: start, Seconds: 15, Samples: 16,
		Incidents: []live.Incident{{Kind: "external", Start: 1, Last: 2, Checks: 2, Restored: &recovered}},
	}
	r := &inspect.Result{Kind: "monitor", Started: start, Monitor: m, Facts: map[string]string{"watch.partial": "true"}}
	v := rules.Verdict{ID: "watch_pair", Confidence: "likely"}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		row := ToolTable(r, v, tx).Rows[0]
		if row[1] != "00:00:01" || row[2] != "—" {
			t.Errorf("missing reply reported as measured duration: %v", row)
		}
		md := ToolMarkdown(r, v, tx, true)
		for _, want := range []string{"| 23:59:58 | 00:00:01 | — |", `"last_seen_s": 2`, `"restored_s": 4`, `"checks": 2`} {
			if !strings.Contains(md, want) {
				t.Errorf("%s missing %s", lang, want)
			}
		}
		letter := MonitorLetter(tx, r)
		html, err := letter.HTML()
		if err != nil {
			t.Fatal(err)
		}
		for _, content := range []string{letter.Text, html} {
			if !strings.Contains(content, "23:59:58 – 23:59:59") || !strings.Contains(content, "00:00:01") ||
				!strings.Contains(content, tx.Tools["ev_external_restored"]) || strings.Contains(content, tx.Tools["letter_open"]) ||
				strings.Contains(content, "23:59:58 – 00:00:01") {
				t.Errorf("%s letter misrepresents the gap: %s", lang, letter.Text)
				break
			}
		}
	}
}
