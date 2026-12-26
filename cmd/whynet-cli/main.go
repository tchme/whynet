// Command whynet-cli checks a site from the console: the same core as the app.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"whynet/internal/etw"
	"whynet/internal/inspect"
	"whynet/internal/probe"
	"whynet/internal/report"
	"whynet/internal/rulepack"
	"whynet/locales"
	"whynet/rules"
)

var language = flag.String("lang", "ru", "language for diagnoses and reports (ru or en)")

func main() {
	if probe.QUICMain(os.Args[1:]) { // the HTTP/3 child
		return
	}
	if ran, err := etw.HelperMain(os.Args[1:], nil); ran { // the elevated helper (UDP, frames)
		if err != nil {
			fmt.Fprintln(os.Stderr, "whynet:", err)
			os.Exit(1)
		}
		return
	}
	asJSON := flag.Bool("json", false, "print facts and raw evidence as JSON")
	save := flag.Bool("save", false, "save the AI report (.md) in the current folder")
	noHide := flag.Bool("no-hide", false, "keep private values in the Markdown report")
	noBrowser := flag.Bool("no-browser", false, "skip loading the page in a hidden Edge/Chrome")
	stability := flag.Bool("live", false, "stability check: ping the chain (router, ISP, internet, server) while you play")
	app := flag.Bool("app", false, "app check: record a running program's TCP connections and check its servers (no name: list programs)")
	load := flag.Int("load", 0, "latency under load: total test data in MiB (16, 64 or 256), downloads and uploads via speed.cloudflare.com")
	monitor := flag.Int("monitor", 0, "watch for connection drops for 15, 60 or 180 minutes (Ctrl+C finishes early)")
	traffic := flag.Bool("traffic", false, "with -monitor or -health: measure per-app TCP and UDP byte totals (asks for admin rights)")
	correlate := flag.Bool("correlate", false, "with -monitor: include Windows network events during this check")
	events := flag.Int("events", 0, "network events in Windows over the last 1 or 24 hours")
	series := flag.Int("series", 0, "repeat an HTTPS HEAD request for one public server (10 to 30 attempts)")
	watch := flag.Bool("watch", false, "with -app: retain the last minute until Ctrl+Alt+L, then ten seconds more (TCP only)")
	game := flag.String("steam-game", "", "with -app steam: check the cached icon and background of this AppID")
	online := flag.Bool("steam-online", false, "with -steam-game: also request those two images from Steam")
	timeline := flag.Bool("timeline", false, "with -steam-game: mark opening and seeing the image with Ctrl+Alt+L")
	download := flag.Bool("download", false, "with -app: compare incoming traffic, CPU and physical disk activity (asks for admin rights)")
	udp := flag.Bool("udp", false, "with -app: record its UDP too (games, voice); asks for admin rights")
	frames := flag.Bool("frames", false, "with -live: record the game's frames too (stalls: is it the computer?); asks for admin rights")
	sites := flag.Bool("sites", false, "popular sites check: is the whole internet down, a part of it, or one site (the list is built in)")
	windowsHealth := flag.Bool("health", false, "check Windows network settings, ping, loss, DNS, traffic, events, MTU, IPv4/IPv6 and CDN samples (read-only)")
	dur := flag.Duration("for", 2*time.Minute, "with -live: how long to record (Ctrl+C ends it early); at most 1h. With -app: 30s by default, at most 2m")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `whynet-cli %s — why doesn't a site open?

usage: whynet-cli [flags] <site>
       whynet-cli -live [-frames] [-for 2m] [game server]
       whynet-cli -load 16|64|256
       whynet-cli -monitor 15|60|180 [-traffic] [-correlate] [public host]
       whynet-cli -events 1|24
       whynet-cli -series 10..30 <host>
       whynet-cli -app [-udp] [-for 30s] [program or PID]
       whynet-cli -app -download [-for 30s] <program or PID>
       whynet-cli -app -watch <program or PID>
       whynet-cli -app [-watch|-timeline] -steam-game ID [-steam-online] steam
       whynet-cli -health [-traffic]
       whynet-cli -sites

`, report.Version)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *language != "ru" && *language != "en" {
		fmt.Fprintln(os.Stderr, "whynet: -lang must be ru or en")
		os.Exit(2)
	}
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) {
		// An explicitly disabled boolean flag does not select a mode.
		if value, ok := f.Value.(flag.Getter); ok {
			if enabled, boolean := value.Get().(bool); boolean && !enabled {
				return
			}
		}
		set[f.Name] = true
	})
	var tool inspect.Options
	switch {
	case set["monitor"]:
		tool = inspect.Options{Kind: "monitor", Amount: *monitor, Host: flag.Arg(0)}
	case set["events"]:
		tool = inspect.Options{Kind: "journal", Amount: *events}
	case set["series"]:
		tool = inspect.Options{Kind: "series", Amount: *series, Host: flag.Arg(0)}
	}
	if !validModeArgs(set, flag.NArg()) || (tool.Kind != "" && !validToolArgs(tool, set, flag.NArg())) || (set["for"] && *dur <= 0) {
		flag.Usage()
		os.Exit(2)
	}
	badApp := (*watch || set["steam-game"] || *online || *download) && (!*app || flag.NArg() != 1)
	if *download && (*watch || *timeline || *udp || *online || set["steam-game"]) {
		badApp = true
	}
	if badApp || (*timeline && (*watch || *game == "")) || (*watch && (*udp || set["for"])) || ((*online || set["steam-game"]) && *game == "") {
		flag.Usage()
		os.Exit(2)
	}
	var err error
	switch {
	case tool.Kind != "":
		err = runTool(tool, *asJSON, *save, !*noHide, inspect.Extras{Traffic: *traffic, Events: *correlate})
	case set["load"]:
		err = runLoad(*load, *asJSON, *save, !*noHide)
	case *sites && flag.NArg() == 0:
		err = runSites(*asJSON, *save, !*noHide)
	case *windowsHealth && flag.NArg() == 0:
		err = runHealth(*asJSON, *save, !*noHide, *traffic)
	case *app && flag.NArg() <= 1:
		d := 30 * time.Second
		if set["for"] {
			d = min(max(*dur, 5*time.Second), 2*time.Minute)
		}
		err = runApp(flag.Arg(0), d, *udp, *asJSON, *save, !*noHide, appCapture{watch: *watch, game: *game, online: *online, timeline: *timeline, download: *download})
	case *stability && flag.NArg() <= 1:
		err = runLive(flag.Arg(0), min(*dur, time.Hour), *frames, *asJSON, *save, !*noHide)
	case !*stability && !*app && !*windowsHealth && !*sites && flag.NArg() == 1:
		err = run(flag.Arg(0), *asJSON, *save, !*noHide, !*noBrowser)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "whynet:", err)
		os.Exit(1)
	}
}

// Validate mode selection before any network operation or elevation.
func validModeArgs(set map[string]bool, args int) bool {
	if set["health"] {
		return validHealthArgs(set, args)
	}
	n := 0
	for _, mode := range []string{"monitor", "events", "series", "load", "sites", "app", "live"} {
		if set[mode] {
			n++
		}
	}
	if n > 1 || set["load"] && args != 0 {
		return false
	}
	return (!set["traffic"] && !set["correlate"] || set["monitor"]) &&
		(!set["udp"] || set["app"]) && (!set["frames"] || set["live"]) &&
		(!set["for"] || set["app"] || set["live"]) && (!set["no-browser"] || n == 0)
}

func writeAppTable(w io.Writer, v *report.AppTable, indent string) {
	if v == nil {
		return
	}
	fmt.Fprintln(w, v.Title)
	for _, line := range v.Summary {
		fmt.Fprintln(w, indent+line)
	}
	if len(v.Rows) > 0 {
		fmt.Fprintln(w, indent+strings.Join(v.Columns, " | "))
		for _, row := range v.Rows {
			fmt.Fprintln(w, indent+strings.Join(row, " | "))
		}
	}
	if v.Note != "" {
		fmt.Fprintln(w, indent+v.Note)
	}
}

func run(site string, asJSON, save, hide, browser bool) error {
	store, markers, err := rulepack.Open()
	if err != nil {
		return err
	}
	rs := store.Load(time.Now()).Site
	t, err := locales.Load(*language)
	if err != nil {
		return err
	}
	// shortcut: no Ctrl+C handling here: killing the CLI ends its hidden browser (a job object) and the next
	// run removes its profile folder; add signal.NotifyContext if a half-finished verdict is ever wanted.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var onStep func(probe.Step)
	if !asJSON {
		onStep = func(s probe.Step) { writeSiteStep(os.Stdout, t, s) }
	}
	env := probe.DefaultEnv(markers)
	if !browser {
		env.Browser = nil
	}
	res, err := probe.Run(ctx, env, site, onStep)
	if errors.Is(err, probe.ErrSitePort) {
		return errors.New(t.UI["site_port"])
	}
	if errors.Is(err, probe.ErrBadInput) {
		return errors.New(t.UI["bad_input"])
	}
	if err != nil {
		return err
	}
	v := rules.Match(rs, res.Facts())

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"verdict": v, "check": res}); err != nil {
			return err
		}
	} else {
		d := t.Diagnoses[v.ID]
		facts := res.Facts()
		fmt.Printf("\n%s (%s)\n%s\n→ %s\n", d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, facts), locales.Fill(d.Advice, facts))
	}
	if save {
		return saveReport(report.FileName(res, hide), report.Markdown(res, v, t, hide))
	}
	return nil
}

func writeSiteStep(w io.Writer, t *locales.Texts, s probe.Step) {
	// TLS can revise the DNS result. Explain the new finding instead of
	// printing the original lookup and its duration a second time.
	if s.ID == "dns" && s.Status == "warn" && s.Facts["dns.match"] == "differ" {
		fmt.Fprintf(w, "  %s %s\n", t.Status[s.Status], t.Note(s.Facts, true))
		return
	}
	fmt.Fprintf(w, "%s %s%s\n", t.Status[s.Status], t.Steps[s.ID].Name, report.StepTime(t, s))
	if info := report.StepInfo(t, s); info != "" {
		fmt.Fprintf(w, "  %s\n", info)
	}
	if d := report.ImageDNS(t, s); d != nil {
		fmt.Fprintf(w, "  %s\n  %s\n", d.Title, d.Hint)
		fmt.Fprintf(w, "  %-22s  %12s  %s\n", d.Headers[0], d.Headers[1], d.Headers[2])
		for _, row := range d.Rows {
			fmt.Fprintf(w, "  %-22s  %12s  %s\n", row[0], row[1], row[2])
		}
		if d.Note != "" {
			fmt.Fprintf(w, "  %s\n", d.Note)
		}
	}
}

func saveReport(name, text string) error {
	path := name
	for n := 2; ; n++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			path = fmt.Sprintf("%s-%d.md", strings.TrimSuffix(name, ".md"), n)
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(text)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(path)
			return err
		}
		fmt.Fprintln(os.Stderr, "\nreport:", path)
		return nil
	}
}
