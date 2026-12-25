package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/domain"
	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/locales"
	"whynet/rules"
)

// The app check in the window (docs/appcheck.md): pick a program, record its connections while the
// person repeats what fails, check each server.

const appMaxRecord = 2 * time.Minute

// AppServerView is one server of the program, for the recording screen and the "Details" table.
type AppServerView struct {
	SeriesHost string `json:"series_host,omitempty"`
	Proto      string `json:"proto"`     // TCP, UDP
	Label      string `json:"label"`     // its name, or its address and port
	NameFrom   string `json:"name_from"` // where the name came from; "" while recording
	Addr       string `json:"addr"`      // address:port
	Owner      string `json:"owner"`
	Ad         bool   `json:"ad"`
	Content    bool   `json:"content"`
	Conns      int    `json:"conns"`
	Seen       string `json:"seen"` // what the program went through
	SeenTone   string `json:"seen_tone"`
	Check      string `json:"check"` // whynet's own check; "" while recording
	Tone       string `json:"tone"`
	Ping       string `json:"ping"`
	Zapret     string `json:"zapret"`
}

// AppTick is the recording screen's state, sent once a second as "app-tick".
type AppTick struct {
	Download  string          `json:"download,omitempty"`
	Remaining int             `json:"remaining"`
	Seconds   int             `json:"seconds"`
	Conns     int             `json:"conns"`
	Cut       int             `json:"cut"`
	Stuck     int             `json:"stuck"`
	UDP       bool            `json:"udp"` // UDP is being recorded
	UDPSent   int             `json:"udp_sent"`
	UDPRecv   int             `json:"udp_recv"`
	Servers   []AppServerView `json:"servers"` // TCP, then UDP
}

// AppView is a finished app check as the window shows it.
type AppView struct {
	ChangedGames []string                `json:"changed_games,omitempty"`
	Tables       []*report.AppTable      `json:"tables,omitempty"`
	Exe          string                  `json:"exe"`
	Comparison   *report.SiteComparison  `json:"comparison,omitempty"`
	Program      string                  `json:"program"`
	Summary      string                  `json:"summary"`
	Verdict      VerdictView             `json:"verdict"`
	Steps        []StepView              `json:"steps"`
	Servers      []AppServerView         `json:"servers"`
	Zapret       bool                    `json:"zapret"`             // a zapret column is worth showing
	UDPNote      string                  `json:"udp_note,omitempty"` // why UDP was not recorded when it was asked for
	Activity     *report.AppObservations `json:"activity,omitempty"`
}

// appTones colour the app verdicts; anything not listed is "bad".
var appTones = map[string]string{
	"app_download_limited": "warn", "app_download_disk": "warn", "app_download_cpu": "warn", "app_download_drop": "warn", "app_download_steady": "ok",
	"app_timeline_cached": "warn", "app_timeline_missing": "warn",
	"app_ok": "ok", "app_no_traffic": "warn", "app_flaky": "warn", "app_lossy": "warn", "app_router_path": "warn",
	"app_game_filter_none": "warn", "app_dpi_conflict": "warn", "app_dpi_not_listed": "warn", "app_dpi_fails": "warn", "unknown": "warn",
	"app_no_traffic_any": "warn", "app_udp_freezes": "warn", "app_udp_ok": "ok",
	"app_incomplete": "warn", "app_udp_partial": "warn",
	"app_window_slow": "warn", "app_steam_web": "warn", "app_delay_unclear": "warn", "app_steam_image": "warn", "app_steam_fetch": "warn",
}

// ListPrograms is the picker's list: programs with a window or with connections right now.
func (a *App) ListPrograms() ([]probe.Program, error) {
	return probe.ListPrograms(a.markers.Browsers)
}

type AppOptions struct {
	Library  bool   `json:"library"`
	Events   bool   `json:"events"`
	Names    bool   `json:"names"`
	UDP      bool   `json:"udp"`
	Compare  bool   `json:"compare"`
	Watch    bool   `json:"watch"`
	GameID   string `json:"gameId"`
	Online   bool   `json:"online"`
	Timeline bool   `json:"timeline"`
	Download bool   `json:"download"`
}

// SteamGames is called only after opting into the local game picker.
func (a *App) SteamGames() []probe.SteamGame { return probe.SteamGames(a.ctx) }

// RecordApp records the program's TCP connections (and with udp its UDP, after a UAC prompt) until
// FinishApp (or 2 minutes), sending "app-tick" once a second, then checks its servers, sending each
// step as "app-step". CancelApp ends it without a check: the result is then nil.
func (a *App) RecordApp(exe string, opts AppOptions) (*AppView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	a.appDone, a.appCancel, a.appCanceled = done, cancel, false
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.appDone, a.appCancel = nil, nil
		a.mu.Unlock()
		a.end()
	}()

	if opts.UDP && opts.Watch {
		return nil, errors.New(tx.App["watch_tcp"])
	}
	if opts.Library && (!strings.EqualFold(exe, "steam.exe") || opts.GameID != "" || opts.Watch || opts.Download || opts.Online || opts.Timeline) {
		return nil, errors.New(tx.App["library_invalid"])
	}
	if opts.Events && opts.Watch {
		return nil, errors.New(tx.Tools["invalid"])
	}
	if opts.Timeline && (opts.Watch || opts.GameID == "") {
		return nil, errors.New(tx.App["timeline_invalid"])
	}
	if opts.Download && (opts.UDP || opts.Watch || opts.Timeline || opts.GameID != "" || opts.Online) {
		return nil, errors.New(tx.App["download_invalid"])
	}
	if (opts.GameID != "" || opts.Online) && (!strings.EqualFold(exe, "steam.exe") || !probe.ValidSteamID(opts.GameID)) {
		return nil, errors.New(tx.App["game_invalid"])
	}
	var previous *report.AppSummary
	if opts.Compare {
		a.mu.Lock()
		if last := a.lastApp; last != nil && strings.EqualFold(exe, last.Exe) {
			s := report.SummarizeApp(last)
			previous = &s
		}
		a.mu.Unlock()
		if previous == nil {
			return nil, errors.New(tx.App["compare_missing"])
		}
	}
	udpRes := probe.UDPRecording{State: "off"}
	var udpRec *probe.UDPRecorder
	var down *probe.DownloadRecorder
	if opts.Download {
		down = probe.StartDownload()
		defer down.Close()
	}
	stopUDP := func() probe.UDPRecording { return udpRes }
	if opts.UDP {
		udpRec, stopUDP = probe.StartUDP() // waits for the UAC answer
	}
	if ctx.Err() != nil {
		stopUDP()
		return nil, nil
	}
	var names *probe.NameCapture
	if opts.Names && !opts.Watch && !opts.Download {
		names = probe.StartNames(exe)
		defer names.Close()
	}
	var selection *probe.SteamSelection
	var library *probe.LibraryCapture
	if opts.Library {
		library = probe.WatchLibrary(ctx)
		defer library.Close()
	}
	if opts.GameID != "" {
		selection = probe.BeginSteamGame(ctx, opts.GameID)
	}
	if ctx.Err() != nil {
		stopUDP()
		return nil, nil
	}
	recCtx := ctx
	marks := probe.NewAppMarks()
	if opts.Watch {
		marks = probe.NewWatchMarks()
	} else {
		var stopRec context.CancelFunc
		recCtx, stopRec = context.WithTimeout(ctx, appMaxRecord)
		defer stopRec()
	}
	start := time.Now()
	var stopControls func() *live.Monitoring
	if opts.Events {
		stopControls = inspect.Sidecar(ctx, a.markers)
	}
	a.mu.Lock()
	a.appMarks = marks
	a.mu.Unlock()
	hot := live.ListenAppHotkey(a.MarkAppDelay)
	runtime.EventsEmit(a.ctx, "app-ready")
	show := func() {}
	if opts.Watch {
		show = a.recordInTray(tx.App["watch_tip"])
	}
	capture := &probe.CaptureOptions{Names: names, UDP: udpRec, Game: selection, Timeline: opts.Timeline, Download: down, Library: opts.Library}
	recording, err := probe.RecordApp(recCtx, exe, a.markers.Browsers, capture, marks, done, func(s []probe.AppServer) {
		t := a.appTick(s, time.Since(start))
		if down != nil {
			status, rate := down.Latest(time.Now())
			if status != "recorded" {
				t.Download = tx.App["download_"+status]
			} else {
				t.Download = locales.Fill(tx.App["download_live"], map[string]string{"rate": report.ReceiveRate(tx, rate)})
			}
		}
		if opts.Watch {
			t.Remaining = marks.Remaining()
		}
		if udpRec != nil {
			t.UDP = true
			for _, u := range udpRec.Snapshot() {
				t.UDPSent, t.UDPRecv = t.UDPSent+u.Sent, t.UDPRecv+u.Recv
				t.Servers = append(t.Servers, a.udpView(&u))
			}
		}
		runtime.EventsEmit(a.ctx, "app-tick", t)
	})
	hot.Close()
	var index *probe.LibraryIndex
	if opts.Library && err == nil && recording.Activity != nil {
		index = library.Finish(recording.Started, recording.Started.Add(recording.Duration))
		recording.Activity.Library = index.Summary()
	}
	var controls *live.Monitoring
	if stopControls != nil {
		controls = stopControls()
	}
	show()
	a.mu.Lock()
	a.appMarks = nil
	a.mu.Unlock()
	udpRes = stopUDP()
	if errors.Is(err, probe.ErrTCPTable) {
		return nil, errors.New(tx.App["tcp_unavailable"])
	}
	if err != nil {
		return nil, fmt.Errorf("%s", locales.Fill(tx.App["not_running"], map[string]string{"name": exe}))
	}
	a.mu.Lock()
	canceled := a.appCanceled
	a.mu.Unlock()
	if canceled {
		return nil, nil
	}

	// Local checks can take seconds. Stop showing recording controls immediately.
	runtime.EventsEmit(a.ctx, "app-checking")
	checkCtx, cancelCheck := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelCheck()
	if opts.GameID != "" && recording.Activity != nil {
		recording.Activity.Artwork = selection.Finish(checkCtx, opts.Online)
	}
	env := probe.DefaultEnv(a.markers)
	env.Echo = live.Ping
	res := recording.Check(checkCtx, env, exe, udpRes, probe.DNSCacheNames(), func(s probe.Step) {
		runtime.EventsEmit(a.ctx, "app-step", a.stepView(s))
	})
	if ctx.Err() != nil {
		return nil, nil
	}
	v := rules.Match(a.diagnoses.App, res.Facts())
	res.Library = index
	if opts.Events {
		res.Combined = inspect.AppTimeline(ctx, res, controls)
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	a.mu.Lock()
	a.lastApp, a.appVerdict, a.prevApp = res, v, previous
	a.mu.Unlock()
	return a.appView(res, v, previous), nil
}

// MarkAppDelay is shared by the button and Ctrl+Alt+L. A closed recording
// never accepts a bookmark while its servers are being checked.
func (a *App) MarkAppDelay() {
	a.mu.Lock()
	m := a.appMarks
	active := a.appDone != nil && !a.appCanceled
	a.mu.Unlock()
	if active && m != nil {
		if count := m.Mark(); count != 0 {
			runtime.EventsEmit(a.ctx, "app-mark", count)
		}
	}
}

// FinishApp ends the recording: whynet checks what it saw so far.
func (a *App) FinishApp() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.appDone != nil {
		close(a.appDone)
		a.appDone = nil
	}
}

// CancelApp ends the recording without a check.
func (a *App) CancelApp() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.appCancel != nil {
		a.appCanceled = true
		a.appCancel()
	}
}

func (a *App) appTick(servers []probe.AppServer, since time.Duration) AppTick {
	t := AppTick{Seconds: int(since.Seconds())}
	for i := range servers {
		s := &servers[i]
		t.Conns, t.Cut, t.Stuck = t.Conns+s.Conns, t.Cut+s.Cut, t.Stuck+s.Stuck
		t.Servers = append(t.Servers, a.serverView(s))
	}
	return t
}

func (a *App) appView(res *probe.AppResult, v rules.Verdict, previous *report.AppSummary) *AppView {
	tx := a.texts()
	facts := res.Facts()
	d := tx.AppDiagnoses[v.ID]
	tone := appTones[v.ID]
	if tone == "" {
		tone = "bad"
	}
	view := &AppView{Program: res.Host, Verdict: VerdictView{
		ID: v.ID, Title: d.Title, Tone: tone, Confidence: tx.Confidence[v.Confidence],
		Explain: locales.Fill(d.Explain, facts), Advice: locales.Fill(d.Advice, facts),
	}}
	view.Exe = res.Exe
	view.ChangedGames = res.Library.ChangedIDs()
	view.Tables = append(report.AppDomains(tx, res), report.EvidenceTables(tx, res.Combined, nil, nil, true)...)
	if previous != nil {
		view.Comparison = report.CompareApp(*previous, report.SummarizeApp(res), tx)
	}
	view.Activity = report.AppActivity(tx, res)
	view.Summary = locales.Fill(tx.App["summary"], map[string]string{"seconds": strconv.Itoa(int(res.Seconds + 0.5)),
		"conns": facts["app.conns"], "servers": facts["app.servers"], "checked": facts["app.checked"]})
	for _, s := range res.Steps {
		view.Steps = append(view.Steps, a.stepView(s))
	}
	for _, s := range res.Servers {
		sv := a.serverView(s)
		if !s.Ad && s.NameFrom != "cert" && s.Port == 443 && domain.Site(s.Name) && (s.Cut > 0 || s.Stuck > 0 || sv.Tone == "bad" || sv.Tone == "warn") {
			sv.SeriesHost = s.Name
		}
		if sv.Zapret != "" && facts["local.dpi_tool"] == "none" {
			sv.Zapret = tx.App["zapret_off"] // installed, not running: its lists change nothing now
		}
		view.Zapret = view.Zapret || sv.Zapret != ""
		view.Servers = append(view.Servers, sv)
	}
	// UDP rows go first when one is in trouble, after TCP otherwise.
	var udpRows []AppServerView
	trouble := false
	for _, s := range res.UDP.Servers {
		uv := a.udpView(s)
		trouble = trouble || uv.SeenTone == "bad" || uv.SeenTone == "warn"
		udpRows = append(udpRows, uv)
	}
	if trouble {
		view.Servers = append(udpRows, view.Servers...)
	} else {
		view.Servers = append(view.Servers, udpRows...)
	}
	if res.UDP.State == "recorded" {
		pk := 0
		for _, s := range res.UDP.Servers {
			pk += s.Sent + s.Recv
		}
		view.Summary += " " + locales.Fill(tx.App["udp_summary"], map[string]string{"packets": strconv.Itoa(pk), "servers": strconv.Itoa(len(res.UDP.Servers))})
	}
	if st := res.UDP.State; st == "declined" || st == "failed" {
		view.UDPNote = tx.App["udp_note_"+st]
	}
	return view
}

// udpView words one UDP server: packets each way, freezes; the ping once it was checked.
func (a *App) udpView(s *probe.UDPServer) AppServerView {
	tx := a.texts()
	w, n := tx.App, func(i int) string { return strconv.Itoa(i) }
	v := AppServerView{Proto: "UDP", Label: s.Label(), Addr: fmt.Sprintf("%s:%d", s.IP, s.Port), Owner: s.Owner, SeenTone: "ok",
		Seen: locales.Fill(w["udp_seen"], map[string]string{"sent": n(s.Sent), "recv": n(s.Recv)})}
	switch {
	case s.NoReply:
		v.Seen, v.SeenTone = v.Seen+" — "+w["udp_seen_noreply"], "bad"
	case s.Stopped:
		v.Seen, v.SeenTone = v.Seen+" — "+w["udp_seen_stopped"], "bad"
	case s.Steady && s.Gaps > 0:
		v.Seen, v.SeenTone = v.Seen+" · "+locales.Fill(w["udp_seen_gaps"], map[string]string{"n": n(s.Gaps), "ms": n(int(s.WorstGapMs))}), "warn"
	case !s.Confirmed():
		v.SeenTone = ""
	}
	v.NameFrom = w["name_"+s.NameFrom]
	if s.Name == "" {
		v.NameFrom = w["name_none"]
	}
	v.Check, v.Tone = "—", v.SeenTone // whynet can't ask a UDP server itself: the dot follows what the program saw
	switch {
	case s.Tries == 0:
		v.Ping = "—"
	case s.Lost == s.Tries:
		v.Ping = w["udp_ping_silent"]
	default:
		v.Ping = fmt.Sprintf("%d %s", s.PingMs, tx.Report["ms"])
		if s.Lost > 0 {
			v.Ping += " · " + locales.Fill(tx.Report["lost"], map[string]string{"lost": n(s.Lost), "tries": n(s.Tries)})
		}
	}
	return v
}

// serverView words one server for the window: what the program saw and, once checked, what whynet found.
func (a *App) serverView(s *probe.AppServer) AppServerView {
	tx := a.texts()
	w := tx.App
	n := func(i int) string { return strconv.Itoa(i) }
	v := AppServerView{Proto: "TCP", Label: s.Label(), Addr: fmt.Sprintf("%s:%d", s.IP, s.Port), Ad: s.Ad, Content: s.Content, Conns: s.Conns,
		Owner: s.Owner, SeenTone: "ok", Seen: w["seen_ok"]}
	if s.Name == "" && s.Result == "" {
		v.Label = v.Addr
	}
	switch {
	case s.Troubled() && s.Cut >= s.Stuck:
		v.Seen, v.SeenTone = locales.Fill(w["seen_cut"], map[string]string{"n": n(s.Cut), "of": n(s.Conns)}), "bad"
	case s.Troubled():
		v.Seen, v.SeenTone = locales.Fill(w["seen_stuck"], map[string]string{"n": n(s.Stuck), "of": n(s.Conns)}), "warn"
	case s.Cut+s.Stuck > 0:
		v.Seen = locales.Fill(w["seen_some"], map[string]string{"n": n(s.Cut + s.Stuck), "of": n(s.Conns)})
	}
	if s.Result == "" && s.NameFrom == "" {
		return v // still recording
	}
	v.NameFrom = w["name_"+s.NameFrom]
	if s.Name == "" {
		v.NameFrom = w["name_none"]
	}
	if !s.Checked && s.Result == "" {
		v.Check, v.Tone = w["not_checked"], ""
		return v
	}
	v.Check = w["result_"+s.Result]
	switch {
	case !s.Checked, s.Ad:
		v.Tone = ""
	case s.Blocked() && s.Result != "open":
		v.Tone = "bad"
	case s.Blocked():
		v.Tone = "warn"
	default:
		v.Tone = "ok"
	}
	switch {
	case s.Tries == 0:
		v.Ping = "—"
	case s.PingMs == 0:
		v.Ping = "<1 " + tx.Report["ms"]
	default:
		v.Ping = fmt.Sprintf("%d %s", s.PingMs, tx.Report["ms"])
	}
	if s.Lost > 0 {
		v.Ping += " · " + locales.Fill(tx.Report["lost"], map[string]string{"lost": n(s.Lost), "tries": n(s.Tries)})
	}
	if s.DPIName != "" || s.DPIIP != "" {
		yes := func(x string) bool { return x == "true" }
		switch {
		case yes(s.DPIName) || yes(s.DPIIP):
			v.Zapret = w["zapret_yes"]
		default:
			v.Zapret = w["zapret_no"]
		}
	}
	return v
}
