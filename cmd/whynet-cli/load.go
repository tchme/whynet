package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"whynet/internal/live"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

func runLoad(budget int, asJSON, save, hide bool) error {
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	if !live.ValidLoadBudget(budget) {
		return errors.New(t.Live["load_bad_limit"])
	}
	_, markers, err := rules.Load()
	if err != nil {
		return err
	}
	rs, err := rules.LoadLatency()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	res := live.RunLoad(ctx, live.DefaultEnv(markers), budget, func(phase string) {
		if !asJSON {
			fmt.Println(t.Live["load_"+phase])
		}
	})
	if res == nil {
		return ctx.Err()
	}
	v := rules.Match(rs, res.Facts)
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"check": res, "verdict": v}); err != nil {
			return err
		}
	} else {
		view := report.LoadTable(res, v, t)
		fmt.Println(view.Title)
		fmt.Println(view.Explain)
		fmt.Println(view.Advice)
		fmt.Println(strings.Join(view.Columns, " | "))
		for _, row := range view.Rows {
			fmt.Println(row.Name, strings.Join(row.Pings, " | "), row.Info)
		}
		fmt.Println(view.Note)
	}
	if save {
		return saveReport(report.LoadFileName(res), report.LoadMarkdown(res, v, t, hide))
	}
	return nil
}
