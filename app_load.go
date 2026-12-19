package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"whynet/internal/live"
	"whynet/internal/report"
	"whynet/rules"
)

// The load test never starts as part of a game recording or a repeat.
func (a *App) CheckLoad(budget int) (*report.LoadView, error) {
	tx := a.texts()
	if !live.ValidLoadBudget(budget) {
		return nil, errors.New(tx.Live["load_bad_limit"])
	}
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	a.loadCancel = cancel
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.loadCancel = nil
		a.mu.Unlock()
	}()
	rs, err := rules.LoadLatency()
	if err != nil {
		return nil, errors.New(tx.Live["load_failed"])
	}
	res := live.RunLoad(ctx, live.DefaultEnv(a.markers), budget, func(phase string) {
		runtime.EventsEmit(a.ctx, "load-phase", phase)
	})
	if res == nil || ctx.Err() != nil {
		return nil, nil
	}
	v := rules.Match(rs, res.Facts)
	a.mu.Lock()
	a.lastLoad, a.loadVerdict = res, v
	a.mu.Unlock()
	return report.LoadTable(res, v, tx), nil
}

func (a *App) CancelLoad() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.loadCancel != nil {
		a.loadCancel()
	}
}
