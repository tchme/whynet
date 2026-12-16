package main

import (
	"errors"
	"time"

	"whynet/internal/rulepack"
)

// Only the publisher's name and revision numbers reach the window.
type RuleView struct {
	Provider string `json:"provider"`
	Revision uint32 `json:"revision"`
	Previous uint32 `json:"previous"`
	Offered  uint32 `json:"offered"`
	Warning  bool   `json:"warning"`
}

func (a *App) ruleView() RuleView {
	return RuleView{
		Provider: a.bundles.Provider(), Revision: a.diagnoses.Revision, Previous: a.diagnoses.Previous,
		Offered: a.candidate.Revision, Warning: a.diagnoses.Warning,
	}
}

// RuleStatus reads local data only. Finished results keep their original verdicts.
func (a *App) RuleStatus() RuleView {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running && a.bundles != nil {
		a.diagnoses = a.bundles.Load(time.Now())
		if a.candidate.Revision <= a.diagnoses.Highest {
			a.candidate = rulepack.Candidate{}
		}
	}
	return a.ruleView()
}

// CheckRuleUpdates fetches one static file only on request. Activation is a separate action.
func (a *App) CheckRuleUpdates() (RuleView, error) {
	if !a.begin() {
		return RuleView{}, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	a.candidate = rulepack.Candidate{}
	current := a.diagnoses
	a.mu.Unlock()
	candidate, err := a.bundles.Check(a.ctx, current)
	if err != nil && !errors.Is(err, rulepack.ErrCurrent) {
		key := "rules_invalid"
		if errors.Is(err, rulepack.ErrUnavailable) {
			key = "rules_unavailable"
		}
		return RuleView{}, errors.New(a.texts().UI[key])
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.candidate = candidate
	return a.ruleView(), nil
}

// InstallRules accepts only the number the window just showed, never rule data.
func (a *App) InstallRules(revision uint32) (RuleView, error) {
	return a.changeRules(revision, 0, false)
}

func (a *App) RollbackRules(revision, previous uint32) (RuleView, error) {
	return a.changeRules(revision, previous, true)
}

func (a *App) changeRules(revision, previous uint32, rollback bool) (RuleView, error) {
	ui := a.texts().UI
	if !a.begin() {
		return RuleView{}, errors.New(ui["busy"])
	}
	defer a.end()
	a.mu.Lock()
	defer a.mu.Unlock()
	current, candidate := a.diagnoses, a.candidate
	if revision == 0 || a.bundles.Provider() == "" || (rollback && (revision != current.Revision || previous != current.Previous)) ||
		(!rollback && revision != candidate.Revision) {
		return RuleView{}, errors.New(ui["rules_changed"])
	}
	var next rulepack.State
	var err error
	if rollback {
		next, err = a.bundles.Rollback(current, time.Now())
	} else {
		next, err = a.bundles.Install(current, candidate, time.Now())
	}
	a.candidate = rulepack.Candidate{}
	if err != nil {
		a.diagnoses = a.bundles.Load(time.Now())
		key := "rules_write_error"
		switch {
		case errors.Is(err, rulepack.ErrChanged), errors.Is(err, rulepack.ErrCurrent):
			key = "rules_changed"
		case errors.Is(err, rulepack.ErrSignature), errors.Is(err, rulepack.ErrInvalid), errors.Is(err, rulepack.ErrTime):
			key = "rules_invalid"
		}
		return RuleView{}, errors.New(ui[key])
	}
	a.diagnoses = next
	return a.ruleView(), nil
}
