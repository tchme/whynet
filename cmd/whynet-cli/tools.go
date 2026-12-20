package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"whynet/internal/inspect"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func validToolArgs(o inspect.Options, set map[string]bool, args int) bool {
	name := o.Kind
	if name == "journal" {
		name = "events"
	}
	n := 0
	if name == "series" || name == "monitor" && o.Host != "" {
		n = 1
	}
	for flag := range set {
		if name == "monitor" && (flag == "traffic" || flag == "correlate") {
			continue
		}
		switch flag {
		case name, "json", "save", "no-hide", "lang":
		default:
			return false
		}
	}
	return args == n && o.Valid()
}

func runTool(o inspect.Options, asJSON, save, hide bool, extra inspect.Extras) error {
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	_, markers, err := rules.Load()
	if err != nil {
		return err
	}
	rs, err := rules.LoadTools()
	if err != nil {
		return err
	}
	interrupt, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx := interrupt
	var done <-chan struct{}
	if o.Kind == "monitor" {
		ctx = context.Background()
		done = interrupt.Done()
		if !asJSON {
			fmt.Println(t.Tools["watching"])
		}
	}
	r := inspect.RunWith(ctx, markers, o, extra, done, func(p inspect.Progress) {
		if asJSON {
			return
		}
		if x := p.Pulse; x != nil && x.Seconds%60 == 0 {
			fmt.Println(locales.Fill(t.Tools["progress"], map[string]string{"sec": strconv.Itoa(x.Seconds), "n": strconv.Itoa(x.Count)}))
		}
		if a := p.Attempt; a != nil {
			fmt.Printf("%d/%d · %s\n", a.Number, o.Amount, t.Tools["stage_"+a.Stage])
		}
		if a := p.Service; a != nil {
			fmt.Printf("%s · %s · %d %s\n", a.At.Format("15:04:05"), t.Tools["stage_"+a.Stage], a.TotalMs, t.Report["ms"])
		}
	})
	if r == nil {
		if interrupt.Err() != nil {
			return interrupt.Err()
		}
		return errors.New(t.Tools["failed"])
	}
	v := rules.Match(rs, r.Facts)
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"check": r, "verdict": v}); err != nil {
			return err
		}
	} else {
		view := report.ToolTable(r, v, t)
		fmt.Println(view.Title)
		fmt.Println(view.Explain)
		fmt.Println(view.Advice)
		for _, s := range view.Summary {
			fmt.Println(s)
		}
		if len(view.Rows) > 0 {
			fmt.Println(strings.Join(view.Columns, " | "))
			for _, line := range view.Rows {
				fmt.Println(strings.Join(line, " | "))
			}
		}
		fmt.Println(view.Note)
		for _, table := range view.Tables {
			fmt.Println()
			fmt.Println(table.Title)
			for _, line := range table.Summary {
				fmt.Println(line)
			}
			if len(table.Rows) > 0 {
				fmt.Println(strings.Join(table.Columns, " | "))
				for _, row := range table.Rows {
					fmt.Println(strings.Join(row, " | "))
				}
			}
			if table.Note != "" {
				fmt.Println(table.Note)
			}
		}
	}
	if save {
		return saveReport(report.ToolFileName(r), report.ToolMarkdown(r, v, t, hide))
	}
	return nil
}
