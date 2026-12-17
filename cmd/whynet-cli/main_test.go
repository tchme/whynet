package main

import (
	"os"
	"strings"
	"testing"

	"whynet/internal/probe"
	"whynet/locales"
)

func TestSiteStepProgress(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	dns := probe.Step{ID: "dns", Status: "ok", Ms: 71, Facts: map[string]string{"dns.match": "differ"}}
	writeSiteStep(&b, tx, dns)
	writeSiteStep(&b, tx, probe.Step{ID: "tls", Status: "ok", Facts: map[string]string{"tls.status": "ok", "tls.alt": "ok"}})
	writeSiteStep(&b, tx, probe.Step{ID: "quic", Status: "skip", Facts: map[string]string{"quic.offered": "false", "quic.status": "closed"}})
	if got := b.String(); strings.Contains(got, tx.Status["warn"]) || !strings.Contains(got, tx.Report["dns_verified"]) ||
		!strings.Contains(got, tx.Report["quic_optional"]) || strings.Contains(got, "HTTP/3 (QUIC) (0") {
		t.Fatalf("working site: %s", got)
	}
	b.Reset()
	writeSiteStep(&b, tx, dns)
	writeSiteStep(&b, tx, probe.Step{ID: "tls", Status: "fail", Facts: map[string]string{"tls.status": "reset", "tls.alt": "ok"}})
	dns.Status = "warn"
	writeSiteStep(&b, tx, dns)
	if got := b.String(); strings.Count(got, tx.Steps["dns"].Name) != 1 || !strings.Contains(got, tx.Status["warn"]+" "+tx.Note(dns.Facts, true)) ||
		strings.Contains(got, tx.Report["dns_verified"]) {
		t.Fatalf("revised DNS step: %s", got)
	}
}

func TestImageDNSConsole(t *testing.T) {
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	writeSiteStep(&b, tx, probe.Step{ID: "res", Status: "warn", Facts: map[string]string{"res.image_host": "img.example.com"},
		Evidence: map[string]any{"image_dns": []probe.ImageDNSRow{
			{Success: 2, Total: 2, MedianMs: 93},
			{Name: "Quad9", Server: "9.9.9.9", Total: 2, Rounds: []probe.ImageDNSRound{{DNS: "nxdomain"}, {DNS: "empty"}}},
			{Name: "Cloudflare", Server: "1.1.1.1", Total: 2, Rounds: []probe.ImageDNSRound{{DNS: "timeout"}, {DNS: "timeout"}}},
		}}})
	for _, want := range []string{"img.example.com", "Quad9 (9.9.9.9)", "2/2", "93 мс", tx.UI["image_dns_no_ip"], tx.UI["image_dns_timeout"], tx.UI["image_dns_neutral"]} {
		if want == "" || !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in %s", want, b.String())
		}
	}
}

func TestSaveReportPreservesPreviousFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, text := range []string{"first", "second", "third"} {
		if err := saveReport("check.md", text); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"check.md": "first", "check-2.md": "second", "check-3.md": "third"} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
