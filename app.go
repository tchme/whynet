package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/domain"
	"whynet/internal/history"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/internal/rulepack"
	"whynet/internal/second"
	"whynet/internal/update"
	"whynet/locales"
	"whynet/rules"
)

// App is what the window calls. One check runs at a time and each mode keeps its result.
type App struct {
	ctx       context.Context
	bundles   *rulepack.Store
	diagnoses rulepack.State // fixed for the duration of a check
	candidate rulepack.Candidate
	markers   probe.Markers
	t         *locales.Texts // immutable Russian default
	selected  atomic.Pointer[locales.Texts]

	stop context.CancelFunc // cancels ctx: the window is closing (or an update was installed)

	mu          sync.Mutex
	running     bool
	fixing      bool          // a fix or undo batch is applying changes: closing the window waits for it
	browserDone chan struct{} // closed by FinishBrowser to end a visible browser check
	pending     *update.Release
	last        *probe.Result
	prevSite    *report.SiteSummary // only for an explicit repeat of the same address
	history     history.Store
	archives    [2]*report.Archive // in memory only, independent of check history and repair plans
	statusFeed  *second.Source
	remote      *second.Observation
	ownRec      *probe.OwnRecord // read from the window, waiting for CompareHAR
	verdict     rules.Verdict

	session     *live.Session // a stability check being recorded
	hotkey      *live.Hotkey
	lastLive    *live.Result
	prevLive    *live.Result // the check "Проверить ещё раз и сравнить" compares with
	liveVerdict rules.Verdict
	loadCancel  context.CancelFunc
	tools       map[string]toolResult
	toolCancel  context.CancelFunc
	toolDone    chan struct{}
	lastLoad    *live.LoadResult
	loadVerdict rules.Verdict

	appDone     chan struct{}      // closed by FinishApp to end a recording
	appCancel   context.CancelFunc // CancelApp: end the recording without a check
	appCanceled bool
	appMarks    *probe.AppMarks // only while recording, after the UAC prompt
	lastApp     *probe.AppResult
	prevApp     *report.AppSummary
	appVerdict  rules.Verdict

	healthRules   []rules.Rule
	referencePath string
	health        *healthState // the last Windows network health check and the fixes since

	sitesCancel   context.CancelFunc // StopSites: end the popular sites check, keeping the finished sites
	lastSites     *probe.SitesResult
	sitesVerdict  rules.Verdict
	sitesVerdicts map[string]rules.Verdict // each finished site's own verdict, by host
}

func NewApp() (*App, error) {
	store, m, err := rulepack.Open()
	if err != nil {
		return nil, err
	}
	hrs, err := rules.LoadHealth()
	if err != nil {
		return nil, err
	}
	t, err := locales.Load("ru")
	if err != nil {
		return nil, err
	}
	return &App{bundles: store, diagnoses: store.Load(time.Now()), healthRules: hrs, markers: m, t: t}, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx, a.stop = context.WithCancel(ctx) // shutdown cancels it, and every check ends through it
	a.setupHistory()
	a.statusFeed = second.Configure(os.Getenv("WHYNET_STATUS_URL"))
}

// CheckUpdate returns a newer release from GitHub, or nil when there's none or GitHub can't be asked.
func (a *App) CheckUpdate() *update.Release {
	rel, err := update.Latest(a.ctx)
	if err != nil || !update.Newer(rel.Version, report.Version) {
		return nil
	}
	a.mu.Lock()
	a.pending = rel
	a.mu.Unlock()
	return rel
}

// Update installs the release CheckUpdate found and restarts into it. When that fails, it opens
// the release page for a manual download and returns the error; the old exe keeps working.
func (a *App) Update() error {
	tx := a.texts()
	if !a.begin() {
		return errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	rel := a.pending
	a.mu.Unlock()
	if rel == nil {
		return errors.New("no update found")
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		err = update.Apply(a.ctx, rel, exe)
	}
	if err != nil {
		switch {
		case errors.Is(err, update.ErrBusy):
			return errors.New(tx.UI["update_already_running"])
		case errors.Is(err, update.ErrCurrent):
			return errors.New(tx.UI["update_already_installed"])
		case errors.Is(err, update.ErrDigest):
			err = errors.New(tx.UI["update_missing_digest"])
		}
		if rel.Page != "" && !a.closing() { // the window is closing: no browser pops up behind it
			runtime.BrowserOpenURL(a.ctx, rel.Page)
		}
		return err
	}
	a.cancelAll() // installed: no check may start any more, and the old process does not wait for itself
	runtime.Quit(a.ctx)
	return nil
}

type StepView struct {
	ImageDNS     [][3]string `json:"image_dns,omitempty"` // resolver, successful attempts, median
	ImageDNSNote string      `json:"image_dns_note,omitempty"`
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Status       string      `json:"status"`
	Ms           int64       `json:"ms"`
	Note         string      `json:"note,omitempty"`
	Facts        [][2]string `json:"facts"`
}

type VerdictView struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Explain    string `json:"explain"`
	Advice     string `json:"advice"`
	Confidence string `json:"confidence"`
	Tone       string `json:"tone"` // ok, warn (fixable on this PC or by the person), bad
}

type CheckView struct {
	Provider        string      `json:"provider,omitempty"`
	Remote          string      `json:"remote,omitempty"`
	PublicName      bool        `json:"public_name"`
	History         HistoryView `json:"history"`
	CanCompareSaved bool        `json:"can_compare_saved"`
	NotRecorded     bool        `json:"not_recorded"`
	Compare         [][3]string `json:"compare,omitempty"` // metric, before, after
	CompareNote     string      `json:"compare_note,omitempty"`
	Host            string      `json:"host"`
	Verdict         VerdictView `json:"verdict"`
	Steps           []StepView  `json:"steps"`
	Hosts           []HostView  `json:"hosts"`
	Slow            []SlowView  `json:"slow"`
	Own             *OwnView    `json:"own,omitempty"` // the person's own browser record, once compared
}

// SlowView is one file that came late or never, for the "Details" table.
type SlowView struct {
	StartMs    int64  `json:"start_ms"`
	File       string `json:"file"` // full address without the query
	Kind       string `json:"kind"`
	Ms         int64  `json:"ms"`
	Unfinished bool   `json:"unfinished"`
	Where      string `json:"where"` // where the time went, or the browser's error
	PingMs     int64  `json:"ping_ms"`
	Lost       int    `json:"lost"`
	Tries      int    `json:"tries"`
}

// HostView is one server the page loads from, for the "Details" table.
type HostView struct {
	Series   bool   `json:"series,omitempty"`
	Host     string `json:"host"`
	Kinds    string `json:"kinds"`
	PingMs   int64  `json:"ping_ms"` // 0: not measured
	Lost     int    `json:"lost"`    // tries that lost a packet, out of Tries
	Tries    int    `json:"tries"`
	KBps     int64  `json:"kbps"`
	Requests int    `json:"requests"` // made by the browser
	Failed   int    `json:"failed"`
	Result   string `json:"result"`
	Tone     string `json:"tone"` // ok, warn, bad, "" (not checked)
}

// hostViews joins the content check and the browser's view of the same servers.
func (a *App) hostViews(res *probe.Result) []HostView {
	tx := a.texts()
	var checks []*probe.HostCheck
	var browser []*probe.BrowserHost
	for _, s := range res.Steps {
		if h, ok := s.Evidence["hosts"].([]*probe.HostCheck); ok {
			checks = h
		}
		if b, ok := s.Evidence["browser"].(probe.BrowserResult); ok {
			browser = b.Hosts
		}
	}
	byHost := map[string]*probe.BrowserHost{}
	for _, b := range browser {
		byHost[b.Host] = b
	}
	var out []HostView
	seen := map[string]bool{}
	words := func(kinds []string) string {
		out := make([]string, len(kinds))
		for i, k := range kinds {
			out[i] = tx.Kinds[k]
		}
		return strings.Join(out, ", ")
	}
	for _, c := range checks {
		v := HostView{Host: c.Host, Kinds: words(c.Kinds), PingMs: c.PingMs, Lost: c.Lost, Tries: c.Tries, KBps: c.KBps,
			Result: tx.Results[c.Result], Tone: hostTone(c.Result)}
		if c.BrowserOK {
			v.Result, v.Tone = tx.Results[c.Result]+" · "+tx.UI["browser_ok"], "warn"
		}
		if b := byHost[c.Host]; b != nil {
			v.Requests, v.Failed = b.Requests, b.Failed
			if v.KBps == 0 {
				v.KBps = b.KBps
			}
		}
		seen[c.Host] = true
		out = append(out, v)
	}
	for _, b := range browser { // the site itself and the servers beyond the check limit, with what the browser saw
		if seen[b.Host] {
			continue
		}
		kinds := probe.BrowserKinds(b.Types)
		if a.markers.IsAd(b.Host) {
			kinds = append(kinds, "ads")
		}
		v := HostView{Host: b.Host, Kinds: words(kinds), Requests: b.Requests, Failed: b.Failed, KBps: b.KBps}
		switch {
		case b.Host == res.Host:
			v.Result, v.PingMs = tx.UI["site_itself"], sitePing(res)
		case len(checks) >= probe.MaxHosts:
			v.Result = locales.Fill(tx.UI["over_limit"], map[string]string{"n": strconv.Itoa(probe.MaxHosts)})
		}
		out = append(out, v)
	}
	for i, h := range out {
		out[i].Series = (h.Failed > 0 || h.Lost > 0 || h.Tone == "bad" || h.Tone == "warn") && domain.Site(h.Host) && !a.markers.IsAd(h.Host)
	}
	return out
}

// sitePing is the site's own connect time, from the TCP step (the content step skips the site).
func sitePing(res *probe.Result) int64 {
	for _, s := range res.Steps {
		tries, _ := s.Evidence["tries"].([]map[string]any)
		for _, t := range tries {
			if ms, ok := t["ms"].(int64); ok && t["result"] == "ok" {
				return ms
			}
		}
	}
	return 0
}

// slowViews lists the files that came late or never, with their server's ping.
func (a *App) slowViews(res *probe.Result) []SlowView {
	tx := a.texts()
	var files []*probe.SlowFile
	checks := map[string]*probe.HostCheck{}
	for _, s := range res.Steps {
		if b, ok := s.Evidence["browser"].(probe.BrowserResult); ok {
			files = b.Slow
		}
		if hs, ok := s.Evidence["hosts"].([]*probe.HostCheck); ok {
			for _, h := range hs {
				checks[h.Host] = h
			}
		}
	}
	var out []SlowView
	for _, f := range files {
		v := SlowView{File: f.URL, Kind: tx.Kinds[f.Kind], StartMs: f.StartMs, Ms: f.Ms, Unfinished: f.Unfinished, Where: tx.Phases[f.Phase]}
		if f.Error != "" && f.Phase != "none" {
			v.Where = f.Error
		}
		if c := checks[f.Host]; c != nil {
			v.PingMs, v.Lost, v.Tries = c.PingMs, c.Lost, c.Tries
		}
		out = append(out, v)
	}
	return out
}

func hostTone(result string) string {
	switch result {
	case "ok":
		return "ok"
	case "slow", "gone", "error":
		return "warn"
	}
	return "bad"
}

type InfoView struct {
	History  HistoryView       `json:"history"`
	Steps    []StepView        `json:"steps"`
	AppSteps []StepView        `json:"app_steps"` // the app check's steps
	UI       map[string]string `json:"ui"`
	Live     map[string]string `json:"live"`
	Tools    map[string]string `json:"tools"`
	App      map[string]string `json:"app"`
	Version  string            `json:"version"`
	Browser  string            `json:"browser"` // chromium or firefox: the default browser, for the record instructions
	Health   map[string]string `json:"health"`
	// The Windows network health check's areas, all waiting.
	HealthAreas []StepView `json:"health_areas"`
	// The popular sites check's words, and its sites all waiting.
	Sites    map[string]string `json:"sites"`
	SiteRows []SiteRowView     `json:"site_rows"`
}

// tones colour the verdict; anything not listed is "bad".
var tones = map[string]string{
	"all_ok": "ok", "bot_check": "ok", "browser_ok": "ok", "http_reached": "warn",
	"browser_document": "warn", "browser_denied": "warn", "browser_script_denied": "warn", "browser_script_unavailable": "warn",
	"site_blocks_you": "warn", "hosts_entry": "warn", "no_such_site": "warn", "isp_dns_down": "warn", "clock_wrong": "warn",
	"proxy_in_way": "warn", "https_intercepted": "warn", "proxy_path_broken": "warn", "sni_blocked_router": "warn", "tcp_cut_h3_ok": "warn", "unknown": "warn",
	"content_stall": "warn", "content_blocked": "warn", "content_slow": "warn", "content_flaky": "warn", "page_slow": "warn",
	"content_image_dns": "warn",
	"page_script":       "warn", "page_blank": "warn",
	"content_late_loss": "warn", "content_late_server": "warn", "content_late": "warn", "content_lossy": "warn",
	"browser_empty": "warn", "quic_transfer": "warn",
	"own_blocked": "warn", "own_blocked_ads": "warn", "own_failed": "warn", "own_late": "warn", "own_clean": "warn",
	"dpi_conflict": "warn", "dpi_not_listed": "warn", "dpi_strategy_fails": "warn", "dpi_off": "warn",
}

// Info is what the window shows before the first check.
func (a *App) Info() InfoView {
	return a.info(a.historyView(a.history.Read()))
}

func (a *App) info(h HistoryView) InfoView {
	tx := a.texts()
	steps := make([]StepView, len(probe.StepIDs))
	for i, id := range probe.StepIDs {
		steps[i] = StepView{ID: id, Name: tx.Steps[id].Name, Status: "wait"}
	}
	appSteps := make([]StepView, len(probe.AppStepIDs))
	for i, id := range probe.AppStepIDs {
		appSteps[i] = StepView{ID: id, Name: tx.Steps[id].Name, Status: "wait"}
	}
	return InfoView{History: h, Steps: steps, AppSteps: appSteps, UI: tx.UI, Live: tx.Live, App: tx.App, Version: report.Version, Browser: probe.DefaultBrowserFamily(),
		Health: tx.Health, HealthAreas: a.healthAreas(), Sites: tx.Sites, SiteRows: a.siteRows(), Tools: tx.Tools}
}

// Check runs one check, sending each finished step as a "step" event.
func (a *App) Check(site string) (*CheckView, error) {
	return a.check(site, probe.DefaultEnv(a.markers), 2*time.Minute)
}

// RepeatSiteCheck uses the exact input of the last completed site check.
func (a *App) RepeatSiteCheck() (*CheckView, error) {
	return a.repeatSite(func(input string) (*probe.Result, error) {
		return a.collectSite(input, probe.DefaultEnv(a.markers), 2*time.Minute)
	})
}

func (a *App) repeatSite(check func(string) (*probe.Result, error)) (*CheckView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	last, verdict := a.last, a.verdict
	a.mu.Unlock()
	if last == nil {
		return nil, errors.New(tx.UI["bad_input"])
	}
	res, err := check(last.Input)
	if err != nil {
		return nil, err
	}
	prev := report.SummarizeSite(last, verdict)
	return a.finishSiteWith(res, &prev), nil
}

// CheckInBrowser runs the check with the browser step in a visible window the person uses
// (to pass an anti-bot check, log in, play a video). The window sends "browser-progress"
// events; it ends with FinishBrowser or when the person closes it.
func (a *App) CheckInBrowser(site string) (*CheckView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	done := make(chan struct{})
	a.mu.Lock()
	a.browserDone = done
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.browserDone = nil
		a.running = false
		a.mu.Unlock()
	}()
	env := probe.DefaultEnv(a.markers)
	env.BrowserAlways = true
	env.Browser = func(ctx context.Context, url string) probe.BrowserResult {
		return probe.BrowserSession(ctx, url, probe.BrowserOpts{Visible: true, Done: done,
			Progress: func(p probe.BrowserProgress) { runtime.EventsEmit(a.ctx, "browser-progress", p) }})
	}
	res, err := a.collectSite(site, env, 15*time.Minute)
	if err != nil {
		return nil, err
	}
	res.Interactive = true // also if the browser step timed out or could not start
	return a.finishSite(res), nil
}

// FinishBrowser ends a visible browser check: whynet takes what the page loaded so far.
func (a *App) FinishBrowser() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.browserDone != nil {
		close(a.browserDone)
		a.browserDone = nil
	}
}

func (a *App) check(site string, env probe.Env, limit time.Duration) (*CheckView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	res, err := a.collectSite(site, env, limit)
	if err != nil {
		return nil, err
	}
	return a.finishSite(res), nil
}

func (a *App) collectSite(site string, env probe.Env, limit time.Duration) (*probe.Result, error) {
	tx := a.texts()
	ctx, cancel := context.WithTimeout(a.ctx, limit)
	defer cancel()
	res, err := probe.Run(ctx, env, site, func(s probe.Step) {
		runtime.EventsEmit(a.ctx, "step", a.stepView(s))
	})
	if errors.Is(err, probe.ErrSitePort) {
		return nil, errors.New(tx.UI["site_port"])
	}
	if errors.Is(err, probe.ErrBadInput) {
		return nil, errors.New(tx.UI["bad_input"])
	}
	return res, err
}

func (a *App) finishSite(res *probe.Result) *CheckView {
	return a.finishSiteWith(res, nil)
}

func (a *App) finishSiteWith(res *probe.Result, previous *report.SiteSummary) *CheckView {
	v := rules.Match(a.diagnoses.Site, res.Facts())
	view := a.view(res, v)
	summary := report.SummarizeSite(res, v)
	a.recordSite(res, summary, view)
	a.addComparison(view, summary, previous)
	a.mu.Lock()
	a.last, a.verdict, a.prevSite = res, v, previous
	a.remote = nil
	a.mu.Unlock()
	return view
}

func (a *App) addComparison(view *CheckView, summary report.SiteSummary, previous *report.SiteSummary) {
	if previous == nil {
		return
	}
	c := report.CompareSite(*previous, summary, a.texts())
	view.CompareNote = c.Note
	for _, row := range c.Rows {
		view.Compare = append(view.Compare, [3]string{row.Label, row.Before, row.After})
	}
}

// view is a finished check as the window shows it.
func (a *App) view(res *probe.Result, v rules.Verdict) *CheckView {
	tx := a.texts()
	facts := res.Facts()
	d := tx.SiteDiagnosis(v.ID, facts)
	tone := tones[v.ID]
	// The site may have answered without granting access to the page.
	if v.ID == "bot_check" || v.ID == "browser_ok" && facts["http.status"] == "403" {
		tone = "warn"
	}
	if tone == "" {
		tone = "bad"
	}
	view := &CheckView{Host: res.Host, PublicName: domain.Site(res.Host), Verdict: VerdictView{
		ID: v.ID, Title: d.Title, Tone: tone, Confidence: tx.Confidence[v.Confidence],
		Explain: locales.Fill(d.Explain, facts), Advice: locales.Fill(d.Advice, facts),
	}}
	for _, s := range res.Steps {
		view.Steps = append(view.Steps, a.stepView(s))
	}
	view.Hosts = a.hostViews(res)
	view.Slow = a.slowViews(res)
	view.Own = a.ownView(res)
	if view.PublicName {
		view.Provider = a.statusFeed.Provider()
	}
	return view
}

func (a *App) stepView(s probe.Step) StepView {
	tx := a.texts()
	v := StepView{ID: s.ID, Name: tx.Steps[s.ID].Name, Status: s.Status, Ms: s.Ms}
	if d := report.ImageDNS(tx, s); d != nil {
		v.ImageDNS, v.ImageDNSNote = d.Rows, d.Note
	}
	for _, k := range slices.Sorted(maps.Keys(s.Facts)) {
		v.Facts = append(v.Facts, [2]string{k, s.Facts[k]})
	}
	v.Note = report.StepInfo(tx, s)
	if v.Note == "" {
		v.Note = tx.Note(s.Facts, s.Status == "fail" || s.Status == "warn" || s.Status == "error")
	}
	return v
}

// report renders the result of the requested mode.
func (a *App) report(kind string, hide bool) (md, name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tx := a.texts()
	switch {
	case a.tools[kind].data != nil:
		r := a.tools[kind]
		return report.ToolMarkdown(r.data, r.verdict, tx, hide), report.ToolFileName(r.data)
	case kind == "health" && a.health != nil && a.health.res != nil:
		h := a.health
		return a.healthReport(h, hide)
	case kind == "sites" && a.lastSites != nil:
		return report.SitesMarkdown(a.lastSites, a.sitesVerdict, a.sitesVerdicts, tx, hide), report.SitesFileName(a.lastSites)
	case kind == "app" && a.lastApp != nil:
		return report.AppWithComparison(a.lastApp, a.appVerdict, tx, hide, a.prevApp), report.AppFileName(a.lastApp, hide)
	case kind == "load" && a.lastLoad != nil:
		return report.LoadMarkdown(a.lastLoad, a.loadVerdict, tx, hide), report.LoadFileName(a.lastLoad)
	case kind == "live" && a.lastLive != nil:
		return report.LiveMarkdown(a.lastLive, a.liveVerdict, tx, hide, a.prevLive), report.LiveFileName(a.lastLive, hide)
	case kind == "site" && a.last != nil:
		return report.SiteMarkdown(a.last, a.verdict, tx, hide, a.prevSite, a.remote), report.FileName(a.last, hide)
	}
	return "", ""
}

// Report is the AI report text for the preview.
func (a *App) Report(kind string, hide bool) (string, error) {
	md, _ := a.report(kind, hide)
	if md == "" {
		return "", errors.New(a.texts().UI["no_report"])
	}
	return md, nil
}

// SaveReport asks where to save the AI report and writes it. "" means the person cancelled.
func (a *App) SaveReport(kind string, hide bool) (string, error) {
	tx := a.texts()
	md, name := a.report(kind, hide)
	if md == "" {
		return "", errors.New(tx.UI["no_report"])
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           tx.UI["save_title"],
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Markdown (*.md)", Pattern: "*.md"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(md), 0o644)
}

// CopyReport puts the AI report on the clipboard.
func (a *App) CopyReport(kind string, hide bool) error {
	md, err := a.Report(kind, hide)
	if err != nil {
		return err
	}
	return runtime.ClipboardSetText(a.ctx, md)
}
