package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func validHealthArgs(set map[string]bool, args int) bool {
	for flag := range set {
		switch flag {
		case "health", "traffic", "json", "save", "no-hide", "lang":
		default:
			return false
		}
	}
	return set["health"] && args == 0
}

// runHealth is the Windows network health check from the console. It only checks: fixing is in the
// window, where the batch is seen before it runs (docs/health.md).
func runHealth(asJSON, save, hide, traffic bool) error {
	rs, err := rules.LoadHealth()
	if err != nil {
		return err
	}
	_, markers, err := rules.Load()
	if err != nil {
		return err
	}
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var onStep func(probe.Step)
	if !asJSON {
		onStep = report.HealthProgress(rs, func(s probe.Step, finds []rules.Rule) {
			fmt.Printf("%s %s (%d %s)", t.Status[report.AreaStatus(s, finds)], t.Steps[s.ID].Name, s.Ms, t.Report["ms"])
			if issue := report.HealthAreaIssue(t, s); issue != "" {
				fmt.Printf(" %s", issue)
			}
			fmt.Println()
		})
	}
	res := health.RunWith(ctx, markers, health.Options{Traffic: traffic}, onStep)
	facts := res.Facts()
	finds := rules.MatchAll(rs, facts)
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"findings": finds, "check": res}); err != nil {
			return err
		}
	} else {
		writeHealthText(os.Stdout, t, res, finds)
	}
	if save {
		return saveReport(report.HealthFileName(res), report.HealthMarkdown(res, finds, nil, nil, nil, t, hide))
	}
	return nil
}

func writeHealthText(w io.Writer, t *locales.Texts, res *health.Result, finds []rules.Rule) {
	fmt.Fprintln(w)
	incomplete := false
	for _, s := range res.Steps {
		if issue := report.HealthAreaIssue(t, s); issue != "" {
			if !incomplete {
				fmt.Fprintln(w, t.Health["head_incomplete"])
				incomplete = true
			}
			fmt.Fprintf(w, "%s %s. %s\n", t.Status[report.AreaStatus(s, finds)], t.Steps[s.ID].Name, issue)
		}
	}
	if len(finds) == 0 && !incomplete {
		fmt.Fprintln(w, t.Health["head_ok"])
	}
	facts := res.Facts()
	for _, f := range finds {
		d := t.HealthFindings[f.ID]
		fmt.Fprintf(w, "[%s] %s\n  %s\n", t.Health["kind_"+f.Kind], locales.Fill(d.Title, facts), locales.Fill(d.Explain, facts))
		if d.Advice != "" {
			fmt.Fprintf(w, "  → %s\n", locales.Fill(d.Advice, facts))
		}
	}
	for _, area := range report.HealthNetwork(res, finds, t, true) {
		for _, v := range area.Tables {
			fmt.Fprintln(w, "\n"+v.Title)
			for _, line := range v.Summary {
				fmt.Fprintln(w, "  "+line)
			}
			if len(v.Rows) > 0 {
				fmt.Fprintln(w, "  "+strings.Join(v.Columns, " | "))
				for _, row := range v.Rows {
					fmt.Fprintln(w, "  "+strings.Join(row, " | "))
				}
			}
			if v.Note != "" {
				fmt.Fprintln(w, "  "+v.Note)
			}
		}
	}
}
