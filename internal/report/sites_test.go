package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestSitesMarkdown(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	opened := &probe.Result{Host: "ya.ru", Steps: []probe.Step{
		{ID: "local", Facts: map[string]string{"local.net": "ok", "local.dpi_tool": "zapret", "local.dpi_listed": "true"},
			Evidence: map[string]any{"hosts_lines": []string{"127.0.0.1 ya.ru"}}},
		{ID: "http", Facts: map[string]string{"http.status": "200", "tls.status": "ok"}, Evidence: map[string]any{
			"redirects": []map[string]any{{"status": 302, "to": "https://ya.ru/home?key=ya-query"}},
			"seen_ip":   "203.0.113.9",
		}},
	}}
	silent := &probe.Result{Host: "vk.com", Steps: []probe.Step{{ID: "tcp", Facts: map[string]string{"tcp.status": "timeout"}}}}
	res := &probe.SitesResult{
		Result: probe.Result{Started: time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC), Mask: map[string]string{"203.0.113.9": "203.0.x.x", "ivan": "[user-name]"},
			Steps: []probe.Step{
				{ID: "local", Facts: map[string]string{"local.net": "ok", "local.dpi_tool": "zapret", "local.windivert": "running"}, Evidence: map[string]any{"os": "Windows 11", "error": `open C:\Users\ivan\x`}},
				{ID: "sites", Status: "warn", Facts: map[string]string{"sites.total": "3", "sites.checked": "2", "sites.ok": "1", "sites.incomplete": "true"}},
			}},
		Sites: []probe.SiteCheck{{Host: "ya.ru", Zone: "ru", Check: opened}, {Host: "vk.com", Zone: "ru", Check: silent}, {Host: "google.com", Zone: "world"}},
	}
	v := rules.Verdict{ID: "sites_partial", Confidence: "likely"}
	per := map[string]rules.Verdict{"ya.ru": {ID: "http_reached", Confidence: "high"}, "vk.com": {ID: "ip_unreachable", Confidence: "likely"}}

	hidden, shown := SitesMarkdown(res, v, per, tx, true), SitesMarkdown(res, v, per, tx, false)
	for _, private := range []string{"203.0.113.9", "ivan", "ya-query"} {
		if strings.Contains(hidden, private) {
			t.Errorf("hidden report leaks %q", private)
		}
		if !strings.Contains(shown, private) {
			t.Errorf("shown report lost %q", private)
		}
	}
	for _, want := range []string{tx.Sites["report_title"], tx.SitesDiagnoses["sites_partial"].Title, "Проверено сайтов: 2 из 3, открылось: 1",
		"ya.ru | " + tx.Diagnoses["http_reached"].Title, "vk.com | " + tx.Diagnoses["ip_unreachable"].Title, "google.com | " + tx.Sites["not_checked"],
		"сайт в списках запрета: " + tx.Sites["per_site"], "203.0.x.x", "`sites.checked`: 2", "- Компьютер: Windows 11", "127.0.0.1 ya.ru"} {
		if !strings.Contains(hidden, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	text, raw, _ := strings.Cut(hidden, "````json\n")
	if strings.Contains(text, "{") {
		t.Errorf("a placeholder is left in the text:\n%s", text)
	}
	raw, _, _ = strings.Cut(raw, "````\n")
	var data struct {
		Verdict rules.Verdict
		Sites   map[string]rules.Verdict
		Check   struct{ Sites []struct{ Host string } }
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil || len(data.Check.Sites) != 3 || data.Sites["vk.com"].ID != "ip_unreachable" || data.Verdict.ID != "sites_partial" {
		t.Errorf("the raw data does not parse or lacks the sites: %v, %+v", err, data)
	}
	if got := SitesFileName(res); got != "whynet-sites-2026-12-16-093000.md" {
		t.Errorf("SitesFileName = %s", got)
	}
}
