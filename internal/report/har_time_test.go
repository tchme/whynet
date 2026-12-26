package report

import (
	"fmt"
	"strings"
	"testing"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestHARReportTime(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, ms := range []int64{0, 1, 1250, 15500} {
			rec := &probe.OwnRecord{Site: "example.com", Requests: 5, ShownMs: ms}
			res := &probe.Result{Input: "https://example.com/", Host: rec.Site}
			res.Steps = []probe.Step{probe.OwnStep(rec, res)}
			md := Markdown(res, rules.Verdict{ID: "own_clean", Confidence: "high"}, tx, true)
			text, raw, ok := strings.Cut(md, "````json\n")
			if !ok {
				t.Fatal("missing embedded JSON")
			}
			_, section, ok := strings.Cut(text, "\n## "+tx.Report["own"]+"\n\n")
			line, _, _ := strings.Cut(section, "\n")
			if !ok || !strings.Contains(line, rec.Site) || strings.Contains(line, "{") {
				t.Fatalf("%s: incomplete HAR summary %q", lang, line)
			}
			measured := ms > 0
			if strings.Contains(line, fmt.Sprintf(" %d %s", ms, tx.Report["ms"])) != measured {
				t.Errorf("%s, %d ms: incorrect HAR timing %q", lang, ms, line)
			}
			if strings.Contains(raw, `"shown_ms"`) != measured || strings.Contains(raw, `"own.shown_s"`) != measured {
				t.Errorf("%s, %d ms: inconsistent HAR timing in JSON", lang, ms)
			}
		}
	}
}
