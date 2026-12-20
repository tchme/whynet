package main

import (
	"errors"
	"os"
	"path/filepath"

	"whynet/internal/history"
	"whynet/internal/probe"
	"whynet/internal/report"
)

// Only display values leave the backend. The page fingerprint stays local to the store.
type HistoryView struct {
	Enabled   bool        `json:"enabled"`
	Favorites []string    `json:"favorites"`
	Visits    []VisitView `json:"visits"`
	Error     string      `json:"error,omitempty"`
}

type VisitView struct {
	Host   string `json:"host"`
	At     int64  `json:"at"`
	Title  string `json:"title"`
	HTTPms int64  `json:"http_ms"` // -1 when there was no HTTP response
}

func (a *App) setupHistory() {
	if dir, err := os.UserCacheDir(); err == nil {
		a.history.Path = filepath.Join(dir, "whynet", "sites.json")
		a.referencePath = filepath.Join(dir, "whynet", "network-baseline.dat")
	}
}

func (a *App) historyView(data history.Data, err error) HistoryView {
	tx := a.texts()
	if err != nil {
		return HistoryView{Error: tx.UI["history_error"]}
	}
	v := HistoryView{Enabled: data.Enabled, Favorites: data.Favorites}
	for _, e := range data.Entries {
		s := e.Summary
		ms := int64(-1)
		if step, ok := s.Stages["http"]; ok && s.HTTP > 0 {
			ms = step.Ms
		}
		title := tx.Diagnoses[s.Verdict.ID].Title
		if title == "" {
			title = tx.Diagnoses["unknown"].Title
		}
		v.Visits = append(v.Visits, VisitView{Host: e.Host, At: s.Started.UnixMilli(), Title: title, HTTPms: ms})
	}
	return v
}

func (a *App) editHistory(change func() (history.Data, error)) (HistoryView, error) {
	tx := a.texts()
	if !a.begin() {
		return HistoryView{}, errors.New(tx.UI["busy"])
	}
	defer a.end()
	d, err := change()
	if errors.Is(err, history.ErrFull) {
		return HistoryView{}, errors.New(tx.UI["favorite_limit"])
	}
	if err != nil {
		return HistoryView{}, errors.New(tx.UI["history_error"])
	}
	return a.historyView(d, nil), nil
}

func (a *App) SetSiteHistory(enabled bool) (HistoryView, error) {
	return a.editHistory(func() (history.Data, error) { return a.history.Enable(enabled) })
}

func (a *App) SetFavorite(host string, add bool) (HistoryView, error) {
	return a.editHistory(func() (history.Data, error) { return a.history.Favorite(host, add) })
}

func (a *App) ClearSiteHistory() (HistoryView, error) {
	return a.editHistory(func() (history.Data, error) {
		data, err := a.history.Clear()
		if err == nil {
			a.mu.Lock()
			if a.prevSite != nil && a.prevSite.Saved {
				a.prevSite = nil
			}
			a.mu.Unlock()
		}
		return data, err
	})
}

// CompareSuccessful reuses the latest result, with no network calls or extra history entry.
func (a *App) CompareSuccessful() (*CheckView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	last, v := a.last, a.verdict
	a.mu.Unlock()
	if last == nil {
		return nil, errors.New(tx.UI["history_none"])
	}
	d, err := a.history.Read()
	if err != nil {
		return nil, errors.New(tx.UI["history_error"])
	}
	prev := d.Success(last)
	summary := report.SummarizeSite(last, v)
	if prev == nil || summary.HAR || summary.Visible {
		return nil, errors.New(tx.UI["history_none"])
	}
	prev.Saved = true
	view := a.view(last, v)
	view.History = a.historyView(d, nil)
	a.addComparison(view, summary, prev)
	a.mu.Lock()
	a.prevSite = prev
	if a.remote != nil {
		view.Remote = report.SecondText(*a.remote, tx)
	}
	a.mu.Unlock()
	return view, nil
}

func (a *App) recordSite(res *probe.Result, summary report.SiteSummary, view *CheckView) {
	if a.history.Path == "" || a.closing() {
		return
	}
	data, err := a.history.Record(res, summary)
	a.fillHistory(view, res, summary, data, err)
}

func (a *App) fillHistory(view *CheckView, res *probe.Result, summary report.SiteSummary, data history.Data, err error) {
	view.History = a.historyView(data, err)
	view.CanCompareSaved = !summary.HAR && !summary.Visible && data.Success(res) != nil
	view.NotRecorded = data.Enabled && (summary.HAR || summary.Visible || history.Page(res.Input) == "")
}
