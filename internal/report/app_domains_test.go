package report

import (
	"testing"

	"whynet/internal/probe"
	"whynet/locales"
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
