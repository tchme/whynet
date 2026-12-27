package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

// The Windows network health check in the window (docs/health.md): check, list every finding, fix
// what was found with undo, check again.

// HealthFindingView is one finding as the window shows it.
type HealthFindingView struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // problem, advice, info
	Title string `json:"title"`
	Text  string `json:"text"`
	Tag   string `json:"tag"`             // починю / совет / исправлено...
	State string `json:"state,omitempty"` // after a fix: fixed, left, gone, unconfirmed
}

// HealthOutcomeView is one action of a fix batch: planned (Status "") or done.
type HealthOutcomeView struct {
	Text     string `json:"text"`
	DoneText string `json:"done_text,omitempty"` // the same, done: shown once it went through
	Status   string `json:"status"`              // "", ok, fail
	Error    string `json:"error,omitempty"`
	Admin    bool   `json:"admin,omitempty"` // runs through the elevated helper
}

// HealthView is a finished health check (or the re-check after a fix) as the window shows it.
type HealthView struct {
	Reference      *report.AppTable     `json:"reference,omitempty"`
	CanSave        bool                 `json:"can_save"`
	CanDelete      bool                 `json:"can_delete"`
	ReferenceError bool                 `json:"reference_error"`
	Head           string               `json:"head"`
	Tone           string               `json:"tone"` // bad, warn, ok
	Areas          []StepView           `json:"areas"`
	Network        []report.NetworkArea `json:"network,omitempty"`
	Finds          []HealthFindingView  `json:"finds"` // problems and advice
	Infos          []HealthFindingView  `json:"infos"`
	OKAreas        []string             `json:"ok_areas"` // names of the areas with nothing found
	Plan           []HealthOutcomeView  `json:"plan"`     // what "Починить" will do
	Admin          bool                 `json:"admin"`    // the plan asks for administrator rights
	FixLabel       string               `json:"fix_label"`
	FixNote        string               `json:"fix_note"`
	Fixable        bool                 `json:"fixable"` // something besides the cache cleanup
	After          bool                 `json:"after"`   // the re-check after a fix or an undo
	Done           []HealthOutcomeView  `json:"done,omitempty"`
	Declined       bool                 `json:"declined,omitempty"`
	Undo           bool                 `json:"undo"`      // "Вернуть как было" has something to take back
	UndoList       []HealthOutcomeView  `json:"undo_list"` // what it would run
}

// healthState is the last health check and what was done since.
type healthState struct {
	res     *health.Result
	finds   []rules.Rule
	plan    health.Plan
	batches []report.HealthBatch
	after   *health.Result // the re-check after the last batch
	afterF  []rules.Rule
	display healthDisplay
}

// Keep the exact confirmation context. Changing languages must never refresh
// the approved journal version or drop a warning from the last batch.
type healthDisplay struct {
	batch     report.HealthBatch
	previous  []rules.Rule
	mode      string
	actions   []health.Action
	issues    []health.UndoIssue
	available bool
}

func (h *healthState) latest() (*health.Result, []rules.Rule) {
	if h.after != nil {
		return h.after, h.afterF
	}
	return h.res, h.finds
}

func (a *App) healthReport(h *healthState, hide bool) (string, string) {
	_, issues, _, _ := health.InspectUndo()
	return report.HealthMarkdown(h.res, h.finds, h.batches, h.after, h.afterF, a.texts(), hide, issues...), report.HealthFileName(h.res)
}

func (h *healthState) batch(after *health.Result, finds []rules.Rule, outs []health.Outcome, undo, declined bool) (report.HealthBatch, []rules.Rule) {
	bt := report.HealthBatch{Undo: undo, Outcomes: outs, Declined: declined}
	before, previous := h.latest()
	if before != nil {
		bt.BeforeFacts = before.Facts()
		if !undo {
			bt.States = report.HealthFixStates(before, after, previous, finds, outs)
			for _, f := range previous {
				if f.Fix == "" || bt.States[f.ID] == "" {
					continue
				}
				bt.Total++
				if bt.States[f.ID] == "fixed" {
					bt.Fixed++
				}
			}
		}
	}
	return bt, previous
}

// HealthAreas are the areas for the checking screen, all waiting.
func (a *App) healthAreas() []StepView {
	out := make([]StepView, len(health.Areas))
	for i, id := range health.Areas {
		out[i] = StepView{ID: id, Name: a.texts().Steps[id].Name, Status: "wait"}
	}
	return out
}

// CheckHealth checks the PC, sending each area as a "health-step" event as it finishes.
func (a *App) CheckHealth() (*HealthView, error) {
	return a.checkHealth(false)
}

// CheckHealthWithTraffic is an explicit choice for just this manual check.
// Fixes, undo and checks started from other tabs never request ETW access.
func (a *App) CheckHealthWithTraffic() (*HealthView, error) {
	return a.checkHealth(true)
}

func (a *App) checkHealth(traffic bool) (*HealthView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	res, finds := a.runHealth(traffic)
	a.mu.Lock()
	a.health = &healthState{res: res, finds: finds, plan: a.healthPlan(res, finds)}
	h := a.health
	a.mu.Unlock()
	return a.healthView(h, report.HealthBatch{}, nil, ""), nil
}

// begin claims the one running check; false when another runs or the window is closing (a call
// already on its way from the page must not raise a prompt or start a fix without a window).
func (a *App) begin() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running || a.closing() {
		return false
	}
	if now := time.Now(); !a.diagnoses.ValidAt(now) {
		a.diagnoses = a.bundles.Load(now)
	}
	a.running = true
	return true
}

// closing reports whether the window is closing; tests have no context.
func (a *App) closing() bool { return a.ctx != nil && a.ctx.Err() != nil }

func (a *App) cancelAll() {
	if a.stop != nil {
		a.stop()
	}
}

func (a *App) end() {
	a.mu.Lock()
	a.running = false
	a.mu.Unlock()
}

// runHealth runs the check; each area goes out with the status its findings give it so far.
func (a *App) runHealth(traffic bool) (*health.Result, []rules.Rule) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	res := health.RunWith(ctx, a.markers, health.Options{Traffic: traffic}, report.HealthProgress(a.healthRules, func(s probe.Step, finds []rules.Rule) {
		runtime.EventsEmit(a.ctx, "health-step", a.healthStepView(s, finds))
	}))
	res.CompareReference(a.referencePath)
	return res, rules.MatchAll(a.healthRules, res.Facts())
}

// Keep the verified repair plan, rollback context and measurement immutable.
// Only the comparison in this view is replaced.
func (a *App) ChangeNetworkReference(save bool) (*HealthView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	h := a.health
	if h == nil || h.res == nil {
		a.mu.Unlock()
		return nil, errors.New(tx.UI["no_report"])
	}
	cur, _ := h.latest()
	next := *cur
	a.mu.Unlock()
	if err := next.ChangeReference(a.referencePath, save); err != nil {
		return nil, errors.New(tx.Health["ref_failed"])
	}
	next.CompareReference(a.referencePath)
	a.mu.Lock()
	defer a.mu.Unlock()
	if h.after != nil {
		h.after = &next
	} else {
		h.res = &next
	}
	return a.renderHealth(h), nil
}

func (a *App) healthStepView(s probe.Step, finds []rules.Rule) StepView {
	v := a.stepView(s)
	v.Status = report.AreaStatus(s, finds)
	v.Note = report.HealthAreaIssue(a.texts(), s)
	return v
}

// healthPlan is the batch for the fixes the findings offer.
func (a *App) healthPlan(res *health.Result, finds []rules.Rule) health.Plan {
	var fixes []string
	for _, f := range finds {
		if f.Fix != "" && !slices.Contains(fixes, f.Fix) {
			fixes = append(fixes, f.Fix)
		}
	}
	return health.MakePlan(res, fixes)
}

// FixHealth runs the batch the last check offers, sending "health-fix" (the action's index and
// outcome) after each action, then checks again.
func (a *App) FixHealth() (*HealthView, error) {
	return a.runBatch(false)
}

// UndoHealth takes back what the fix batches since the last undo changed.
func (a *App) UndoHealth() (*HealthView, error) {
	return a.runBatch(true)
}

func (a *App) runBatch(undo bool) (*HealthView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	h := a.health
	a.mu.Unlock()
	if h == nil {
		if !undo {
			return nil, errors.New(tx.UI["busy"])
		}
		h = &healthState{}
	}
	outs, declined, issues := func() ([]health.Outcome, bool, []health.UndoIssue) {
		a.mu.Lock()
		a.fixing = true // never interrupted: closing the window waits for the batch (shutdown)
		a.mu.Unlock()
		defer func() { a.mu.Lock(); a.fixing = false; a.mu.Unlock() }()
		return health.Execute(h.plan, undo, a.markers, func(i int, o health.Outcome) {
			runtime.EventsEmit(a.ctx, "health-fix", map[string]any{"i": i, "ok": o.OK, "error": o.Error})
		})
	}()
	res, finds := a.runHealth(false)
	bt, previous := h.batch(res, finds, outs, undo, declined)
	bt.UndoIssues = issues
	a.mu.Lock()
	if a.health == nil || a.health.res == nil { // an undo before any check this run
		a.health = &healthState{res: res, finds: finds}
	}
	a.health.batches = append(a.health.batches, bt)
	a.health.after, a.health.afterF = res, finds
	a.health.plan = a.healthPlan(res, finds)
	h = a.health
	a.mu.Unlock()
	mode := "fix"
	if undo {
		mode = "undo"
	}
	return a.healthView(h, bt, previous, mode), nil
}

// healthView shows the current check and any changes from the immediately preceding batch.
func (a *App) healthView(h *healthState, bt report.HealthBatch, previous []rules.Rule, mode string) *HealthView {
	actions, issues, available, version := health.InspectUndo()
	h.plan.Journal = version
	h.display = healthDisplay{bt, previous, mode, actions, append(issues, bt.UndoIssues...), available}
	return a.renderHealth(h)
}

func (a *App) renderHealth(h *healthState) *HealthView {
	tx := a.texts()
	bt, previous, mode := h.display.batch, h.display.previous, h.display.mode
	actions, issues, available := h.display.actions, h.display.issues, h.display.available
	H := tx.Health
	after := mode != ""
	cur, finds := h.latest()
	facts := cur.Facts()
	v := &HealthView{After: after, Declined: bt.Declined}
	v.CanSave, v.CanDelete, v.ReferenceError = cur.CanSaveReference(), cur.CanDeleteReference(), cur.ReferenceError
	v.Reference = report.ReferenceTable(tx, cur.Comparison, true)
	v.Network = report.HealthNetwork(cur, finds, tx, true)
	for _, act := range actions {
		v.UndoList = append(v.UndoList, HealthOutcomeView{Text: report.HealthAction(tx, act, facts, false),
			DoneText: report.HealthAction(tx, act, facts, true), Admin: act.Admin()})
	}
	v.Undo = available
	incomplete := false
	for _, s := range cur.Steps {
		sv := a.healthStepView(s, finds)
		v.Areas = append(v.Areas, sv)
		incomplete = incomplete || sv.Note != ""
		if sv.Status == "ok" && s.Facts["health.ipv6"] != "none" && !slices.Contains(health.NetworkAreas, s.ID) && !slices.ContainsFunc(finds, func(r rules.Rule) bool { return r.Area == s.ID }) {
			v.OKAreas = append(v.OKAreas, sv.Name)
		}
	}
	view := func(f rules.Rule, facts map[string]string) HealthFindingView {
		d := tx.HealthFindings[f.ID]
		fv := HealthFindingView{ID: f.ID, Kind: f.Kind, Title: locales.Fill(d.Title, facts),
			Text: strings.TrimSpace(locales.Fill(d.Explain, facts) + " " + locales.Fill(d.Advice, facts))}
		switch {
		case f.Kind == "problem" && f.Fix != "":
			fv.Tag = H["tag_fix"]
			if f.Fix != "proxy_off" && f.Fix != "pac_off" { // the person's own proxy setting needs no rights
				fv.Tag = H["tag_fix_admin"]
			}
		case f.Kind == "problem":
			fv.Tag = H["kind_problem"]
		default:
			fv.Tag = H["tag_advice"]
		}
		return fv
	}
	problems, advice := 0, 0
	uncertain := false
	for _, f := range previous {
		state := bt.States[f.ID]
		if state == "" {
			continue
		}
		uncertain = uncertain || state == "unconfirmed" || state == "gone"
		if state == "left" || state == "unconfirmed" && slices.ContainsFunc(finds, func(r rules.Rule) bool { return r.ID == f.ID }) {
			continue // use the current finding and its facts below
		}
		fv := view(f, bt.BeforeFacts)
		fv.State, fv.Tag = state, H["tag_"+state]
		if f.Fix == "dns_auto" {
			// The original advice promises a future switch and describes the pre-check.
			fv.Text = H["after_none"]
			for _, o := range bt.Outcomes {
				if o.OK && o.Action.ID == "dns_source" && o.Action.Value == "dhcp" && o.Action.Adapter == bt.BeforeFacts["health.dns_manual_adapter"] {
					fv.Text = report.HealthOutcomeText(tx, o, bt.BeforeFacts)
				}
			}
		}
		v.Finds = append(v.Finds, fv)
	}
	for _, f := range finds {
		if f.Kind == "info" {
			v.Infos = append(v.Infos, view(f, facts))
			continue
		}
		if f.Kind == "problem" {
			problems++
		} else {
			advice++
		}
		fv := view(f, facts)
		if state := bt.States[f.ID]; state == "unconfirmed" || state == "left" && f.Kind == "problem" {
			fv.State, fv.Tag = state, H["tag_"+state]
		}
		v.Finds = append(v.Finds, fv)
	}

	plural := func(n int, forms string) string { return strconv.Itoa(n) + " " + locales.Plural(n, forms) }
	ok := 0
	for _, o := range bt.Outcomes {
		if o.OK {
			ok++
		}
	}
	failed := ok != len(bt.Outcomes) || (after && len(bt.Outcomes) == 0) || bt.Declined
	switch {
	case mode == "undo" && len(bt.Outcomes) == 0:
		v.Head = H["undo_unconfirmed"]
	case mode == "undo" && failed:
		v.Head = locales.Fill(H["undone_part"], map[string]string{"done": strconv.Itoa(ok), "total": strconv.Itoa(len(bt.Outcomes))})
	case mode == "undo":
		v.Head = H["undone"]
	case mode == "fix" && bt.Total > 0:
		v.Head = bt.FixSummary(tx)
	case mode == "fix" && failed:
		v.Head = H["cleanup_unconfirmed"]
	case mode == "fix":
		v.Head = H["cleaned"]
	case problems > 0 && advice > 0:
		v.Head = locales.Fill(H["head_both"], map[string]string{"problems": plural(problems, H["problem_forms"]), "advice": plural(advice, H["advice_forms"])})
	case problems > 0:
		v.Head = locales.Fill(H["head_problems"], map[string]string{"problems": plural(problems, H["problem_forms"])})
	case advice > 0:
		v.Head = locales.Fill(H["head_advice"], map[string]string{"advice": plural(advice, H["advice_forms"])})
	case incomplete:
		v.Head = H["head_incomplete"]
	default:
		v.Head = H["head_ok"]
	}
	switch {
	case problems > 0:
		v.Tone = "bad"
	case advice > 0 || incomplete || failed || uncertain || bt.Fixed != bt.Total || len(issues) > 0:
		v.Tone = "warn"
	default:
		v.Tone = "ok"
	}

	for _, act := range h.plan.Actions {
		v.Plan = append(v.Plan, HealthOutcomeView{Text: report.HealthAction(tx, act, facts, false),
			DoneText: report.HealthAction(tx, act, facts, true), Admin: act.Admin()})
		v.Admin = v.Admin || act.Admin()
		v.Fixable = v.Fixable || act.ID != "flush_dns" && act.ID != "flush_arp"
	}
	v.FixLabel, v.FixNote = H["clean_button"], H["clean_note"]
	if v.Fixable {
		n := 0
		for _, f := range finds {
			if f.Fix != "" {
				n++
			}
		}
		v.FixLabel = locales.Fill(H["fix_button"], map[string]string{"n": strconv.Itoa(n)})
		v.FixNote = H["fix_note"]
		if v.Admin {
			v.FixNote = H["fix_note_admin"]
		}
	}
	if len(issues) > 0 {
		v.FixNote += "\n" + strings.Join(report.HealthUndoNotes(tx, facts, issues), "\n")
	}
	before := bt.BeforeFacts
	if before == nil {
		before = facts
	}
	for _, o := range bt.Outcomes {
		st := "ok"
		if !o.OK {
			st = "fail"
		}
		e := o.Error
		if e == health.ErrDeclined.Error() || e == health.UndoOverwritten {
			e = "" // the line under the list says it in words
		}
		v.Done = append(v.Done, HealthOutcomeView{Text: report.HealthOutcomeText(tx, o, before), Status: st, Error: e})
	}
	return v
}
