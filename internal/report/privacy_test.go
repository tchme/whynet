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
