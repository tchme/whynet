package main

import (
	"errors"

	"whynet/internal/report"
	"whynet/locales"
)

// During startup, before a saved preference arrives, use the built-in default.
func (a *App) texts() *locales.Texts {
	if t := a.selected.Load(); t != nil {
		return t
	}
	return a.t
}

// LanguageView contains only presentations of results already held by this window.
type LanguageView struct {
	Info     InfoView                    `json:"info"`
	Site     *CheckView                  `json:"site,omitempty"`
	Sites    *SitesView                  `json:"sites,omitempty"`
	Live     *LiveView                   `json:"live,omitempty"`
	Load     *report.LoadView            `json:"load,omitempty"`
	Tools    map[string]*report.ToolView `json:"tools,omitempty"`
	Program  *AppView                    `json:"program,omitempty"`
	Health   *HealthView                 `json:"health,omitempty"`
	Archives *report.ArchiveView         `json:"archives,omitempty"`
}

// SetLanguage never repeats a check, writes history or changes a repair plan.
func (a *App) SetLanguage(lang string) (*LanguageView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	t := a.t
	switch lang {
	case "ru":
	case "en":
		var err error
		if t, err = locales.Load(lang); err != nil {
			return nil, errors.New(a.texts().UI["language_error"])
		}
	default:
		return nil, errors.New(a.texts().UI["language_error"])
	}
	d, err := a.history.Read()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.selected.Store(t)
	v := &LanguageView{Info: a.info(a.historyView(d, err))}
	if a.archives[0] != nil || a.archives[1] != nil {
		v.Archives = report.ArchiveTable(a.archives, t)
	}
	if a.last != nil {
		view := a.view(a.last, a.verdict)
		summary := report.SummarizeSite(a.last, a.verdict)
		a.fillHistory(view, a.last, summary, d, err)
		a.addComparison(view, summary, a.prevSite)
		if a.remote != nil {
			view.Remote = report.SecondText(*a.remote, t)
		}
		v.Site = view
	}
	if a.lastSites != nil {
		v.Sites = a.sitesView(a.lastSites, a.sitesVerdict)
	}
	if a.lastLive != nil {
		v.Live = a.liveView(a.lastLive, a.liveVerdict, a.prevLive)
	}
	if a.lastLoad != nil {
		v.Load = report.LoadTable(a.lastLoad, a.loadVerdict, t)
	}
	if len(a.tools) > 0 {
		v.Tools = make(map[string]*report.ToolView, len(a.tools))
		for kind, res := range a.tools {
			v.Tools[kind] = report.ToolTable(res.data, res.verdict, t)
		}
	}
	if a.lastApp != nil {
		v.Program = a.appView(a.lastApp, a.appVerdict, a.prevApp)
	}
	if a.health != nil {
		v.Health = a.renderHealth(a.health)
	}
	return v, nil
}
