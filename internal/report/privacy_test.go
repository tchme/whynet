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
		"ART-PC": "[computer-name]", "95.24.1.2": "95.24.x.x"}
	for _, c := range []struct{ host, in, want string }{
		{"", `start article C:\Users\art\AppData`, `start article C:\Users\[user-name]\AppData`},
		{"", `Иванов C:\Users\Иван`, `Иванов C:\Users\[user-name]`},
		{"", "art", "[user-name]"},
		{"", "art_backup art-old art2", "[user-name]_backup [user-name]-old art2"},
		{"", "ART-PC ART-PC2", "[computer-name] ART-PC2"},
		{"", "95.24.1.2:443 195.24.1.2 95.24.1.23", "95.24.x.x:443 195.24.1.2 95.24.1.23"},
		{"", `"failed\nart" C:%5CUsers%5Cart \u0022art`, `"failed\n[user-name]" C:%5CUsers%5C[user-name] \u0022[user-name]`},
		{"www.google.com", `www.google.com C:\Users\google`, `www.google.com C:\Users\[user-name]`},
		{"art-pc.lan", "art-pc.lan", "[user-name]-pc.lan"}, // the address names this computer: no exception for it
		{"95.24.1.2", "95.24.1.2", "95.24.x.x"},
	} {
		if got := replacePrivate(private, c.host)(c.in); got != c.want {
			t.Errorf("host %q: %q -> %q, want %q", c.host, c.in, got, c.want)
		}
	}
}
