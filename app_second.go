package main

import (
	"context"
	"errors"

	"whynet/internal/domain"
	"whynet/internal/report"
	"whynet/internal/second"
)

// SecondNetwork is called only after confirmation for this host and provider.
// There is no endpoint argument. Only the URL configured at startup can be used.
func (a *App) SecondNetwork(host, provider string) (string, error) {
	return a.checkSecond(host, provider, a.statusFeed.Lookup)
}

func (a *App) checkSecond(host, provider string, lookup func(context.Context, string) (second.Observation, error)) (string, error) {
	tx := a.texts()
	if !a.begin() {
		return "", errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	last := a.last
	a.mu.Unlock()
	unavailable := errors.New(tx.UI["second_unavailable"])
	if last == nil || last.Host != host || !domain.Site(host) || provider == "" || a.statusFeed.Provider() != provider {
		return "", unavailable
	}
	row, err := lookup(a.ctx, host)
	switch {
	case errors.Is(err, second.ErrMissing):
		return "", errors.New(tx.UI["second_missing"])
	case errors.Is(err, second.ErrStale):
		return "", errors.New(tx.UI["second_stale"])
	case err != nil || row.Host != host || a.closing():
		return "", unavailable
	}
	a.mu.Lock()
	a.remote = &row
	a.mu.Unlock()
	return report.SecondText(row, tx), nil
}
