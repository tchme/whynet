package main

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/inspect"
	"whynet/internal/report"
	"whynet/rules"
)

type toolResult struct {
	data    *inspect.Result
	verdict rules.Verdict
}

func (a *App) CheckTool(o inspect.Options) (*report.ToolView, error) {
	return a.checkOptions(o, inspect.Extras{})
}

func (a *App) CheckMonitor(o inspect.Options, traffic, events bool) (*report.ToolView, error) {
	if o.Kind != "monitor" {
		return nil, errors.New(a.texts().Tools["invalid"])
	}
	return a.checkOptions(o, inspect.Extras{Traffic: traffic, Events: events})
}

func (a *App) checkOptions(o inspect.Options, extra inspect.Extras) (*report.ToolView, error) {
	return a.checkTool(o, func(ctx context.Context, done <-chan struct{}) *inspect.Result {
		return inspect.RunWith(ctx, a.markers, o, extra, done, func(p inspect.Progress) {
			runtime.EventsEmit(a.ctx, "tool-progress", p)
		})
	})
}

func (a *App) checkTool(o inspect.Options, run func(context.Context, <-chan struct{}) *inspect.Result) (*report.ToolView, error) {
	tx := a.texts()
	if !o.Valid() {
		return nil, errors.New(tx.Tools["invalid"])
	}
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	var done chan struct{}
	if o.Kind == "monitor" {
		done = make(chan struct{})
	}
	a.mu.Lock()
	a.toolCancel, a.toolDone = cancel, done
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.toolCancel, a.toolDone = nil, nil
		a.mu.Unlock()
	}()
	rs, err := rules.LoadTools()
	if err != nil {
		return nil, errors.New(tx.Tools["failed"])
	}
	r := run(ctx, done)
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return nil, nil
	}
	if r == nil || r.Kind != o.Kind {
		return nil, errors.New(tx.Tools["failed"])
	}
	v := rules.Match(rs, r.Facts)
	if a.tools == nil {
		a.tools = make(map[string]toolResult)
	}
	a.tools[o.Kind] = toolResult{r, v}
	return report.ToolTable(r, v, tx), nil
}

func (a *App) FinishMonitor() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.toolDone != nil {
		close(a.toolDone)
		a.toolDone = nil
	}
}

func (a *App) CancelTool() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.toolCancel != nil {
		a.toolCancel()
	}
}
