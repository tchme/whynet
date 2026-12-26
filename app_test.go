package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"whynet/internal/health"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/rules"
)

func imageDNSFixture(repeated bool) *probe.Result {
	res := siteFixture(false)
	const host = "shared.akamai.steamstatic.com"
	br := &res.Steps[5]
	br.Status = "warn"
	br.Facts = map[string]string{"br.status": "ok", "br.requests": "215", "br.failed": "30", "br.worst": "timeout", "br.failed_hosts": host}
	br.Evidence["browser"] = probe.BrowserResult{Status: "ok", DomMs: 1600, Requests: 215, Failed: 30,
		Hosts: []*probe.BrowserHost{{Host: host, Requests: 30, Failed: 30, Types: []string{"image"}}},
		Slow:  []*probe.SlowFile{{Host: host, Kind: "image", URL: "https://" + host + "/image.png", Ms: 7689, Unfinished: true, Phase: "none"}}}
	content := &res.Steps[6]
	content.Status = "warn"
	content.Facts = map[string]string{"res.worst": "ip", "res.failed_hosts": host, "res.checked": "3", "res.failed": "1",
		"res.image_host": host, "res.image_system": "2/4", "res.image_alt_score": "4/4", "res.image_alt_clean": "true", "res.image_alt": "Cloudflare (1.1.1.1)"}
	if repeated {
		content.Facts["res.image_fail_both"] = "true"
	}
	content.Evidence = map[string]any{"image_dns": []probe.ImageDNSRow{
		{Success: 2, Total: 4, MedianMs: 193}, {Name: "Google", Server: "8.8.8.8", Success: 2, Total: 4, MedianMs: 193},
		{Name: "Cloudflare", Server: "1.1.1.1", Success: 4, Total: 4, MedianMs: 232},
		{Name: "Quad9", Server: "9.9.9.9", Success: 3, Total: 4, MedianMs: 287},
	}}
	return res
}

func TestImageDNSView(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.setupHistory()
	for _, repeated := range []bool{true, false} {
		a.finishSite(imageDNSFixture(repeated))
		for _, lang := range []string{"ru", "en"} {
			v, err := a.SetLanguage(lang)
			if err != nil {
				t.Fatal(err)
			}
			d, step := v.Site.Verdict, v.Site.Steps[6]
			md, err := a.Report("site", true)
			if err != nil {
				t.Fatal(err)
			}
			if d.Tone != "warn" || (d.ID == "content_image_dns") != repeated || strings.Contains(d.Advice, "1.1.1.1") != repeated ||
				strings.Contains(d.Explain+d.Advice, "{") || len(step.ImageDNS) != 4 || (step.ImageDNSNote == "") != repeated {
				t.Fatalf("%s verdict %+v, step %+v", lang, d, step)
			}
			if strings.Contains(md, "private-input") || step.ImageDNS[0][0] != a.texts().UI["image_dns_system"] {
				t.Fatal("masking or translation failed")
			}
			for _, text := range []string{d.Advice, a.texts().UI["image_dns_method"], step.ImageDNSNote, "2/4", "Cloudflare (1.1.1.1) | 4/4 | 232", `"image_dns"`} {
				if !strings.Contains(md, text) {
					t.Errorf("%s report missing %q", lang, text)
				}
			}
		}
	}
	if a.finishSite(siteFixture(false)).Steps[6].ImageDNS != nil {
		t.Error("old comparison shown on a healthy page")
	}
}

func TestSiteConnectionNotes(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.setupHistory()
	a.last = &probe.Result{Host: "store.steampowered.com", Input: "https://store.steampowered.com", Steps: []probe.Step{
		{ID: "dns", Status: "ok", Ms: 71, Facts: map[string]string{"dns.match": "differ"}},
		{ID: "tls", Status: "ok", Ms: 350, Facts: map[string]string{"tls.status": "ok", "tls.alt": "ok"}},
		{ID: "http", Status: "ok", Facts: map[string]string{"http.status": "200"}},
		{ID: "quic", Status: "skip", Facts: map[string]string{"quic.offered": "false", "quic.status": "closed"},
			Evidence: map[string]any{"handshake": map[string]any{"ms": 168, "error": "peer closed connection"}}},
	}}
	a.verdict = rules.Verdict{ID: "all_ok", Confidence: "high"}
	for _, lang := range []string{"ru", "en"} {
		v, err := a.SetLanguage(lang)
		if err != nil {
			t.Fatal(err)
		}
		steps := v.Site.Steps
		md, err := a.Report("site", true)
		if err != nil {
			t.Fatal(err)
		}
		if steps[0].Status != "ok" || steps[3].Status != "skip" || !strings.Contains(steps[1].Note, "DNS") ||
			!strings.Contains(steps[3].Note, "HTTP/3") || strings.Contains(md, "HTTP/3 (QUIC) — (0") {
			t.Errorf("%s: unexpected connection summary: %+v", lang, steps)
		}
		for _, want := range []string{steps[1].Note, steps[3].Note, "`dns.match`: differ", "`quic.status`: closed", "peer closed connection", `"ms": 168`} {
			if strings.Count(md, want) != 1 {
				t.Errorf("%s: missing or duplicate report text %q", lang, want)
			}
		}
	}
	for _, s := range []probe.Step{
		{ID: "tls", Status: "fail", Facts: map[string]string{"tls.status": "reset", "tls.alt": "ok"}},
		{ID: "tls", Status: "ok", Facts: map[string]string{"tls.status": "ok", "tls.alt": "timeout"}},
		{ID: "quic", Status: "skip", Facts: map[string]string{"quic.status": "closed"}},
		{ID: "quic", Status: "warn", Facts: map[string]string{"quic.status": "silent", "quic.offered": "true"}},
	} {
		note := a.stepView(s).Note
		if note == a.texts().Report["dns_verified"] || note == a.texts().Report["quic_optional"] ||
			(s.Status == "warn" || s.Status == "fail") && note == "" {
			t.Errorf("misleading note %q for %v", note, s.Facts)
		}
	}
}

// Servers the content step didn't check say why: the site itself, or the check limit.
func TestHostViewsExplainUnchecked(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	var checks []*probe.HostCheck
	for i := range probe.MaxHosts {
		checks = append(checks, &probe.HostCheck{Host: fmt.Sprintf("s%d.example.com", i), Result: "ok"})
	}
	res := &probe.Result{Host: "example.com", Steps: []probe.Step{
		{ID: "tcp", Evidence: map[string]any{"tries": []map[string]any{{"result": "timeout", "ms": int64(6000)}, {"result": "ok", "ms": int64(9)}}}},
		{ID: "browser", Evidence: map[string]any{"browser": probe.BrowserResult{Hosts: []*probe.BrowserHost{
			{Host: "example.com", Requests: 8, Types: []string{"document", "fetch"}},
			{Host: "1.cu.example.com", Requests: 1, Types: []string{"ping"}},
			{Host: "mc.yandex.ru", Requests: 3, Types: []string{"script"}},
		}}}},
		{ID: "res", Evidence: map[string]any{"hosts": checks}},
	}}
	views := map[string]HostView{}
	for _, v := range a.hostViews(res) {
		views[v.Host] = v
	}
	if v := views["example.com"]; v.Result != a.t.UI["site_itself"] || v.PingMs != 9 || v.Kinds != "встроенные окна, данные для скриптов" {
		t.Errorf("the site itself: %+v", v)
	}
	if v := views["1.cu.example.com"]; !strings.Contains(v.Result, "20") || v.Kinds != "данные для скриптов" || v.Requests != 1 {
		t.Errorf("over the limit: %+v", v)
	}
	if v := views["mc.yandex.ru"]; !strings.HasSuffix(v.Kinds, a.t.Kinds["ads"]) {
		t.Errorf("an ad server beyond the limit: %+v", v)
	}
}

// The monitor left of the main one has negative coordinates (the author's: work area x -1920..0).
func TestKeepInside(t *testing.T) {
	for _, c := range []struct{ pos, size, lo, hi, want int32 }{
		{-1000, 1335, -1920, 0, -1335}, // grown past the right edge: moves left
		{-3427, 1335, -1920, 0, -1920}, // already off to the left: back in
		{100, 500, 0, 2560, 100},       // fits: stays
		{100, 3000, 0, 2560, 0},        // wider than the monitor: starts at its edge
	} {
		if got := keepInside(c.pos, c.size, c.lo, c.hi); got != c.want {
			t.Errorf("keepInside(%d, %d, %d, %d) = %d, want %d", c.pos, c.size, c.lo, c.hi, got, c.want)
		}
	}
}

func TestReportsFollowRequestedMode(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.last = &probe.Result{Input: "https://site.example/?token=preview-secret", Host: "site.example"}
	a.lastLive = &live.Result{Input: "game.example"}
	a.lastApp = &probe.AppResult{Result: probe.Result{Host: "fixture.exe"}}
	a.health = &healthState{res: &health.Result{}}
	a.lastSites = &probe.SitesResult{Sites: []probe.SiteCheck{{Host: "ya.ru", Zone: "ru"}}, Result: probe.Result{Steps: []probe.Step{{ID: "local"}}}}
	for _, tc := range []struct{ mode, prefix string }{
		{"health", "whynet-windows-"}, {"site", "whynet-site.example-"}, {"sites", "whynet-sites-"},
		{"app", "whynet-app-fixture.exe-"}, {"live", "whynet-stability-"}, {"site", "whynet-site.example-"},
	} {
		md, name := a.report(tc.mode, true)
		preview, err := a.Report(tc.mode, true)
		if err != nil || md == "" || md != preview || !strings.HasPrefix(name, tc.prefix) {
			t.Errorf("mode %s: filename %q, preview matches %v, error %v", tc.mode, name, preview == md, err)
		}
		if strings.Contains(md, "preview-secret") {
			t.Errorf("mode %s: masked report contains a private query", tc.mode)
		}
	}
	if md, err := a.Report("site", false); err != nil || !strings.Contains(md, "preview-secret") {
		t.Fatalf("explicit unmasked site preview did not include the original query, error %v", err)
	}
	a.lastApp = nil
	if _, err := a.Report("app", true); err == nil {
		t.Fatal("an empty tab fell back to another result")
	}
	if err := a.CopyReport("app", true); err == nil {
		t.Fatal("an empty tab tried to copy a report")
	}
}

func TestHARComparisonUsesSamePage(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	first := &probe.Result{Input: "https://site.example/first", Host: "site.example"}
	a.last = first
	record := func(page string) []byte {
		entries := make([]map[string]any, 5)
		for i := range entries {
			entries[i] = map[string]any{"request": map[string]string{"url": page}, "response": map[string]int{"status": 200}}
		}
		out, err := json.Marshal(map[string]any{"log": map[string]any{"entries": entries}})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const second = "https://site.example/second"
	page := "https://name:password@Site.Example:443/second?private=har-secret#fragment"
	if got, err := a.readHAR(record(page)); err != nil || !got.Recheck || got.Site != "site.example" || got.Page != second {
		t.Fatalf("a different page must be rechecked: %+v %v", got, err)
	}
	failure := errors.New("fixture failed")
	if _, err := a.compareHAR(func(string) (*probe.Result, error) { return nil, failure }); !errors.Is(err, failure) || a.last != first {
		t.Fatalf("failed comparison replaced the previous result: %v", err)
	}
	if _, err := a.compareHAR(func(site string) (*probe.Result, error) {
		if site != second {
			t.Fatalf("fresh check got %q", site)
		}
		return &probe.Result{Input: site, Host: "site.example"}, nil
	}); err != nil || a.last.Input != second || len(first.Steps) != 0 {
		t.Fatalf("wrong page compared: %+v, error %v", a.last, err)
	}
	md, err := a.Report("site", true)
	if err != nil || !strings.Contains(md, `"input": "`+second+`"`) || !strings.Contains(md, `"page_url": "`+second+`"`) {
		t.Fatalf("report must describe the checked page: %v", err)
	}
	if got, err := a.readHAR(record(second + "?changed=1")); err != nil || got.Recheck || got.Page != second {
		t.Fatalf("the same sanitized page should reuse the check: %+v %v", got, err)
	}
	last, rec := a.last, a.ownRec
	if got, err := a.readHAR(record("https://site.example:8443/second")); err == nil || got != (HARInfo{}) || a.last != last || a.ownRec != rec {
		t.Fatal("an unsupported HTTPS port changed the comparison")
	}
	if got, err := a.readHAR(record("https://Other.Example:443/Topic%2FNext?hidden#private")); err != nil || !got.Recheck || got.Page != "https://other.example/Topic%2FNext" {
		t.Fatalf("wrong address for a new host: %+v %v", got, err)
	}
	if _, err := a.repeatSite(func(input string) (*probe.Result, error) {
		if input != second {
			t.Fatalf("repeat got %q, want the last successfully checked page", input)
		}
		return &probe.Result{Input: input, Host: "site.example"}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLiveRemainsBusyUntilCleanup(t *testing.T) {
	s := &live.Session{}
	a := &App{session: s, running: true}
	if a.takeSession() != s {
		t.Fatal("missing session")
	}
	a.CancelLive()
	if a.begin() {
		t.Fatal("another check started while finishing")
	}
	a.end()
	if !a.begin() {
		t.Fatal("still busy after cleanup")
	}
}

func TestUpdateRespectsActiveCheck(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.running = true
	if err := a.Update(); err == nil || err.Error() != a.t.UI["busy"] || !a.running {
		t.Fatal("update entered a busy app")
	}
	a.running = false
	if err := a.Update(); err == nil || a.running {
		t.Fatal("failed update kept the app busy")
	}
}

func TestSitesView(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	opened := &probe.Result{Host: "ya.ru", Steps: []probe.Step{{ID: "site", Facts: map[string]string{
		"dns.system": "ok", "tcp.status": "ok", "tls.status": "ok", "http.status": "200", "http.class": "2xx", "br.status": "off"}}}}
	silent := &probe.Result{Host: "vk.com", Steps: []probe.Step{{ID: "site", Facts: map[string]string{"dns.system": "ok", "tcp.status": "timeout"}}}}
	res := &probe.SitesResult{
		Result: probe.Result{Steps: []probe.Step{{ID: "local", Facts: map[string]string{"local.net": "ok", "local.proxy": "on"}}}},
		Sites:  []probe.SiteCheck{{Host: "ya.ru", Zone: "ru", Check: opened}, {Host: "vk.com", Zone: "ru", Check: silent}, {Host: "google.com", Zone: "world"}},
	}
	v, _ := rules.JudgeSites(a.diagnoses.Site, a.diagnoses.Sites, res)
	view := a.sitesView(res, v)
	want := []SiteRowView{
		{Host: "ya.ru", Zone: "ru", Text: a.t.Sites["row_http_reached"], Tone: "ok"},
		{Host: "vk.com", Zone: "ru", Text: a.t.Diagnoses["ip_unreachable"].Title, Tone: "bad"},
		{Host: "google.com", Zone: "world", Text: a.t.Sites["not_checked"], Tone: ""},
	}
	if !slices.Equal(view.Rows, want) {
		t.Errorf("rows = %+v, want %+v", view.Rows, want)
	}
	if view.Verdict.ID != "sites_partial" || view.Verdict.Tone != "warn" || view.Note == "" {
		t.Errorf("verdict %+v, note %q: want partial, warn and the system proxy note", view.Verdict, view.Note)
	}
	if rows := a.siteRows(); len(rows) != len(a.markers.Popular) || rows[0].Tone != "" || rows[0].Text != "" {
		t.Errorf("rows before the check = %+v", rows)
	}

	a.running = true // another check is running
	if _, err := a.CheckSites(); err == nil || err.Error() != a.t.UI["busy"] {
		t.Errorf("a second start: error %v, want busy", err)
	}
}

// A record that cannot be read gives the app's own text, not a raw Windows error.
func TestUnreadableHARFile(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadHARFile(t.TempDir()); err == nil || err.Error() != a.t.UI["own_unreadable"] || err.Error() == "" {
		t.Fatalf("a folder: %v", err)
	}
	path := filepath.Join(t.TempDir(), "oversized.har")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxHAR+1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadHARFile(path); err == nil || err.Error() != a.t.UI["own_big"] {
		t.Fatalf("oversized file: %v", err)
	}
}

// closingApp is an App whose window can be closed through shutdown, as Wails does.
func closingApp() *App {
	a := &App{}
	a.ctx, a.stop = context.WithCancel(context.Background())
	return a
}

// Closing the window cancels a running check and waits for its cleanup; afterwards nothing may start.
func TestShutdownWaitsForCleanup(t *testing.T) {
	a := closingApp()
	if !a.begin() {
		t.Fatal("begin refused")
	}
	go func() {
		<-a.ctx.Done()
		time.Sleep(100 * time.Millisecond) // the cleanup: kill the browser, remove the profile
		a.end()
	}()
	start := time.Now()
	a.shutdown(context.Background())
	if time.Since(start) < 100*time.Millisecond {
		t.Error("shutdown returned before the cleanup ended")
	}
	if a.begin() {
		t.Error("a check started after the window closed")
	}
}

// Work that never ends cannot keep the process alive for ever.
func TestShutdownIsBounded(t *testing.T) {
	a := closingApp()
	a.running = true
	start := time.Now()
	a.waitIdle(100*time.Millisecond, time.Minute)
	if d := time.Since(start); d < 100*time.Millisecond || d > 3*time.Second {
		t.Errorf("waited %v for work that never ends", d)
	}
}

// A fix batch is never cut short by the short limit: closing the window waits for it to finish.
func TestShutdownLetsFixFinish(t *testing.T) {
	a := closingApp()
	a.running, a.fixing = true, true
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.mu.Lock()
		a.running, a.fixing = false, false
		a.mu.Unlock()
	}()
	start := time.Now()
	a.waitIdle(50*time.Millisecond, 5*time.Second)
	if d := time.Since(start); d < 300*time.Millisecond || d > 3*time.Second {
		t.Errorf("waited %v for a fix that ends after 300 ms", d)
	}
}

// A stability check still inside its prompt when the window closes sets its session later: the wait
// cancels it all the same, and its frame recording is stopped.
func TestShutdownCancelsLateSession(t *testing.T) {
	a := closingApp()
	a.running = true
	stopped := make(chan struct{}, 2)
	env := live.Env{
		Echo: func(ip netip.Addr, _ int, _ time.Duration) (live.Reply, bool, error) {
			return live.Reply{From: ip, RTT: time.Millisecond, Kind: "reply"}, true, nil
		},
		Adapters: func() ([]probe.Adapter, error) {
			return []probe.Adapter{{Name: "Ethernet", Kind: "cable", Gateways: []string{"192.168.1.1"}, Index: 5}}, nil
		},
		RouteIf: func(netip.Addr) (uint32, error) { return 5, nil },
		Local:   func(context.Context) probe.Local { return probe.Local{} },
		ASN:     func(context.Context, string) (string, string) { return "", "" },
		Frames: func(func(uint32, time.Time)) (func() error, error) {
			return func() error { stopped <- struct{}{}; return nil }, nil
		},
		Tick: 2 * time.Millisecond, Timeout: 4 * time.Millisecond, TraceEvery: 5, MaxTicks: 100000,
	}
	s, err := live.Start(a.ctx, env, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		a.mu.Lock()
		a.session = s
		a.mu.Unlock()
	}()
	a.shutdown(context.Background())
	select {
	case <-stopped:
	default:
		t.Error("the late session's frame recording was not stopped")
	}
	if a.running || a.session != nil {
		t.Errorf("still busy: running %v, session %v", a.running, a.session)
	}
}

func TestAppIPv6Display(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	const ip = "2001:db8::1"
	tcp := a.serverView(&probe.AppServer{IP: ip, Port: 443})
	udp := a.udpView(&probe.UDPServer{IP: ip, Port: 443})
	for _, row := range []AppServerView{tcp, udp} {
		if row.Addr != "[2001:db8::1]:443" || row.Label != row.Addr {
			t.Errorf("%s address %q, label %q", row.Proto, row.Addr, row.Label)
		}
	}
}
