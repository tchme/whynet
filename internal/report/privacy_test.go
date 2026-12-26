package report

import (
	"strings"
	"testing"
	"time"

	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestPACAndSSIDPrivacy(t *testing.T) {
	tx, _ := locales.Load("ru")
	pac := "https://pac.example.org/config?key=EXAMPLE123"
	hs := probe.Step{ID: "health_proxy", Facts: map[string]string{"health.proxy_pac": "dead", "health.proxy_pac_url": pac}, Evidence: map[string]any{"inet": map[string]any{"pac": pac}}}
	rs, _ := rules.LoadHealth()
	md := HealthMarkdown(&health.Result{Steps: []probe.Step{hs}}, rules.MatchAll(rs, hs.Facts), nil, nil, nil, tx, true)
	if strings.Contains(md, "EXAMPLE123") {
		t.Fatal("Windows report leaked PAC query")
	}
	ev := map[string]any{"proxy": map[string]any{"pac": pac}}
	p := probe.Result{Steps: []probe.Step{{ID: "local", Evidence: ev}}}
	for _, text := range []string{Markdown(&p, rules.Verdict{}, tx, true), AppMarkdown(&probe.AppResult{Result: p}, rules.Verdict{}, tx, true)} {
		if strings.Contains(text, "EXAMPLE123") {
			t.Fatal("PAC query exposed")
		}
	}
	l := liveResult(time.Now())
	l.WiFi.Last.SSID = "X7"
	l.Local = ev
	m := LiveMarkdown(l, rules.Verdict{}, tx, true, nil)
	if strings.Contains(m, "EXAMPLE123") || strings.Contains(m, "X7") || l.WiFi.Last.SSID != "X7" {
		t.Fatal("failed to isolate masked export")
	}
	l.WiFi.Last.SSID = "net"
	m = LiveMarkdown(l, rules.Verdict{}, tx, true, nil)
	if strings.Contains(m, "why[wifi-name]") || !strings.Contains(m, "[wifi-name]") {
		t.Fatal("SSID must be masked by field")
	}
}

func TestPrivateValuesAreReplacedAsWholeWords(t *testing.T) {
	private := map[string]string{"art": "[user-name]", "Иван": "[user-name]", "google": "[user-name]",
		"ART-PC": "[computer-name]", "HTTPS": "[computer-name]", "DESK": "[computer-name]", "LAB-PC": "[user-name]",
		"95.24.1.2": "95.24.x.x", "95.24.1.3": "95.24.x.x"}
	for _, c := range []struct{ host, in, want string }{
		{"", `start article C:\Users\art\AppData`, `start article C:\Users\[user-name]\AppData`},
		{"", `Иванов C:\Users\Иван`, `Иванов C:\Users\[user-name]`},
		{"", "art", "[user-name]"},
		{"", "art_backup art-old art2", "[user-name]_backup [user-name]-old art2"},
		{"", "ART-PC ART-PC2", "[computer-name] ART-PC2"},
		{"", "95.24.1.2:443 195.24.1.2 95.24.1.23", "95.24.x.x:443 195.24.1.2 95.24.1.23"},
		{"", "95.24.1.2-95.24.1.3 client_95.24.1.2.log", "95.24.x.x-95.24.x.x client_95.24.x.x.log"},
		{"", "X-Forwarded-For: 95.24.1.2, 95.24.1.3", "X-Forwarded-For: 95.24.x.x, 95.24.x.x"},
		{"", `"failed\nart" C:%5CUsers%5Cart \u0022art`, `"failed\n[user-name]" C:%5CUsers%5C[user-name] \u0022[user-name]`},
		{"www.google.com", `www.google.com C:\Users\google`, `www.google.com C:\Users\[user-name]`},
		{"art-pc.lan", "art-pc.lan", "computer-name.lan"}, // the PC name wins over a shorter login
		{"", "aRt-Pc ART-PC2 pre-ART-PC ART-PC-2", "[computer-name] ART-PC2 pre-ART-PC ART-PC-2"},
		{"", "ART-PC.example.org cdn.ART-PC.local.example.org", "ART-PC.example.org cdn.ART-PC.local.example.org"},
		{"", "https://ArT-pC.LoCaL:443/home", "https://computer-name.LoCaL:443/home"},
		{"", "https://https.home.com", "https://https.home.com"},
		{"desK.local", "https://desK.local/path", "https://computer-name.local/path"},
		{"lab-pc.local", "https://lab-pc.local/index", "https://computer-name.local/index"},
		{"lab-pc.lan", "https://LAB-PC.lan/index", "https://computer-name.lan/index"},
		{"art.example.org", `art.example.org C:\Users\art\file`, `art.example.org C:\Users\[user-name]\file`},
		{"", "ArT-pC.local.exe", "[computer-name].local.exe"},
		{"95.24.1.2", "95.24.1.2", "95.24.x.x"},
	} {
		if got := replacePrivate(private, c.host)(c.in); got != c.want {
			t.Errorf("host %q: %q -> %q, want %q", c.host, c.in, got, c.want)
		}
	}
}

func TestProxyCredentialsHiddenAcrossReports(t *testing.T) {
	tx, _ := locales.Load("ru")
	rs, err := rules.LoadHealth()
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range []string{
		"alice:EXAMPLEPASS@proxy.example:8080",
		"http=alice:EXAMPLEPASS@proxy.example:8080;https=bob:OTHERPASS@[::1]:8443",
		"http://alice:EXAMPLEPASS@proxy.example:8080",
		"http=http://alice:EXAMPLEPASS@proxy.example:8080;https=https://bob:OTHERPASS@[::1]:8443",
		"http=alice:EXAMPLEPASS@proxy.example:8080;https=bob:p@ss:OTHERPASS@[::1]:8443",
		"alice:/EXAMPLEPASS@proxy.example:8080",
		"alice:EXAMPLEPASS@proxy.example:8080 https=desk\\bob:OTHERPASS@other.example:80",
	} {
		for _, on := range []bool{false, true} {
			value := map[string]any{"enabled": on, "server": server}
			step := probe.Step{ID: "health_proxy", Status: "ok", Facts: map[string]string{"health.proxy": "off"}, Evidence: map[string]any{"inet": value}}
			if on {
				step.Facts["health.proxy"] = "dead"
				step.Facts["health.proxy_server"] = server
			}
			res := &health.Result{Started: time.Now(), Steps: []probe.Step{step}}
			finds := rules.MatchAll(rs, res.Facts())
			batches := []HealthBatch{{Outcomes: []health.Outcome{
				{Action: health.Action{ID: "proxy_enable", Value: "0", ExpectedProxy: server}, OK: true},
				{Action: health.Action{ID: "winhttp_set", Value: server}, OK: true},
			}}}
			p := &probe.Result{Started: res.Started, Input: "example.org", Host: "example.org", Steps: []probe.Step{{ID: "local", Status: "ok", Evidence: map[string]any{"proxy": value}}}}
			for _, text := range []string{HealthMarkdown(res, finds, batches, res, finds, tx, true), Markdown(p, rules.Verdict{ID: "all_ok"}, tx, true), AppMarkdown(&probe.AppResult{Result: *p}, rules.Verdict{}, tx, true)} {
				if strings.Contains(text, "EXAMPLEPASS") || strings.Contains(text, "OTHERPASS") || strings.Contains(text, "alice:") || strings.Contains(text, "bob:") || !strings.Contains(text, "proxy.example:8080") {
					t.Errorf("proxy login was left in a report or the host was removed (on=%v)", on)
				}
			}
			if !strings.Contains(HealthMarkdown(res, nil, nil, nil, nil, tx, false), "EXAMPLEPASS") {
				t.Fatal("modified original proxy setting")
			}
		}
	}
}

func TestMaskedArchivePreservesSchema(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, _ := locales.Load(lang)
		for _, name := range []string{"dns", "check", "ping", "health", "traffic", "status", "warn", "steps", "findings", "started", "2026", "problem", "alice", "admin", "net", "test", "work", "windows", "Location", "id", "final_url", "echo", "gateway", "peers", "resolvers", "journal", "errors"} {
			r := windowsSample()
			r.Mask = map[string]string{name: "[user-name]"}
			path := "C:/Users/" + name + "/file"
			r.Steps[0].Evidence["error"] = map[string]string{path: path}
			r.Steps[0].Evidence["errors"] = map[string]string{name: "EXTERNAL_KEY", "status": path}
			r.Steps[0].Evidence["headers"] = map[string]string{"Location": "/ok?PRIVATEQUERY"}
			r.Steps[0].Evidence["final_url"] = "/ok?PRIVATEQUERY"
			f := rules.Rule{ID: "health_dns_manual_dead", Area: "health_dns", Kind: "problem"}
			md := HealthMarkdown(r, []rules.Rule{f}, nil, nil, nil, tx, true)
			if strings.Contains(md, path) || strings.Contains(md, "PRIVATEQUERY") || strings.Contains(md, `"`+name+`": "EXTERNAL_KEY"`) {
				t.Fatal("leaked private key or value", name)
			}
			for _, want := range []string{`"traffic": {`, `"echo": {`, `"peers": [`, `"id": "gateway"`, `"resolvers": [`, `"journal": {`, `"Location": "/ok"`, `"final_url": "/ok"`} {
				if !strings.Contains(md, want) {
					t.Errorf("%s: masked structural field %s", name, want)
				}
			}
			a, err := ParseArchive([]byte(md))
			if err != nil || len(a.saved.health) != 1 || a.saved.health[0].Kind != "problem" || a.saved.health[0].ID != f.ID || a.saved.health[0].Area != f.Area ||
				len(a.saved.Check.Steps) != 8 || a.saved.Check.Steps[2].Facts["health.dns_series_ok"] != "1" {
				t.Errorf("masked %s archive for %q lost its schema: %v", lang, name, err)
			}
		}
	}
}

func TestMaskedWindowsProfilePaths(t *testing.T) {
	tx, _ := locales.Load("en")
	res := &probe.Result{Started: time.Now(), Host: "example.com", Input: "example.com", Mask: map[string]string{"user": "[user-name]"}, Steps: []probe.Step{{ID: "local", Status: "ok", Evidence: map[string]any{
		"error": `open C:\Users\ALICE\AppData\Local\file: denied`,
		"pac":   "file:///C:/Users/ab/proxy.pac",
		"home":  `D:\Users\Test User`,
		"file":  `C:\Users\user\AppData`,
	}}}}
	v := rules.Verdict{ID: "all_ok"}
	md := Markdown(res, v, tx, true)
	if strings.Contains(md, "ALICE") || strings.Contains(md, "/ab/") || strings.Contains(md, "Test User") || strings.Contains(md, "[[user-name]") || !strings.Contains(md, "[user-name]") {
		t.Fatal("exposed Windows profile directory")
	}
	if raw := Markdown(res, v, tx, false); !strings.Contains(raw, "ALICE") || !strings.Contains(raw, "/ab/") {
		t.Fatal("modified original evidence")
	}
}
