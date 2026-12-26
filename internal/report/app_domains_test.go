package report

import (
	"slices"
	"strings"
	"testing"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestAppDomains(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		r := &probe.AppResult{Capture: "ok", Servers: []*probe.AppServer{
			{Name: "i.scdn.co", NameFrom: "cert"},
			{IP: "2001:db8::1", Port: 443, Name: "foo.com", NameFrom: "sni", SNINames: []string{"foo.com", "pl.scdn.co"}},
		}, Spotify: []probe.SpotifyCheck{{Host: "i.scdn.co", Cover: true, Result: "ok", Status: 200}, {Host: "pl.scdn.co", Result: "https", Status: 403}}}
		v := AppDomains(tx, r)
		if len(v) != 2 || len(v[1].Rows) != 2 || v[0].Rows[0][1] != tx.App["sample_only"] || v[0].Rows[1][1] != tx.App["name_sni"] {
			t.Fatal(v)
		}
		if addr := v[1].Rows[0][1]; addr != "[2001:db8::1]:443" {
			t.Error(addr)
		}
		for _, table := range v {
			for _, row := range table.Rows {
				for _, s := range row {
					if s == "" {
						t.Fatal(row)
					}
				}
			}
		}
	}
}

func TestAppDomainsCaptureAvailability(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, capture string
			cache, empty  bool
		}{
			{"off", "", false, false},
			{"denied", "failed", false, false},
			{"dns-only", "dns", false, false},
			{"listening", "ok", false, true},
			{"fallback", "failed", true, false},
			{"dns-hit", "dns", true, false},
			{"listening-hit", "ok", true, false},
		} {
			t.Run(lang+"/"+tc.name, func(t *testing.T) {
				s := &probe.AppServer{IP: "203.0.113.15", Port: 443, Conns: 1, Name: "cdn.example.org", NameFrom: "cert"}
				if tc.cache {
					s.NameFrom = "cache"
				}
				r := &probe.AppResult{Capture: tc.capture, Servers: []*probe.AppServer{s}}
				tables := AppDomains(tx, r)
				md := AppMarkdown(r, rules.Verdict{}, tx, true)
				if !strings.Contains(md, s.Name) || strings.Contains(md, tx.App["capture_empty"]) != tc.empty {
					t.Fatal("wrong capture summary or missing TCP result in Markdown")
				}
				if tc.capture == "" {
					if len(tables) != 0 || strings.Contains(md, tx.App["capture_names"]) {
						t.Fatal("unexpected capture section")
					}
					return
				}
				note := tx.App["capture_"+tc.capture]
				if len(tables) != 1 || note == "" || tables[0].Note != note || !strings.Contains(md, note) {
					t.Fatal("missing capture status")
				}
				v := tables[0]
				if slices.Contains(v.Summary, tx.App["capture_empty"]) != tc.empty || (len(v.Rows) > 0) != tc.cache {
					t.Fatalf("summary %q, rows %q", v.Summary, v.Rows)
				}
			})
		}
	}
}
