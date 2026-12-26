package report

import (
	"fmt"
	"slices"

	"whynet/internal/probe"
	"whynet/locales"
)

// AppDomains separates the program's TLS handshakes from WhyNet's own requests.
func AppDomains(t *locales.Texts, r *probe.AppResult) []*AppTable {
	a := t.App
	var tables []*AppTable
	if len(r.Spotify) > 0 {
		v := &AppTable{Title: a["spotify_title"], Note: a["spotify_note"], Columns: []string{a["col_server"], a["domain_source"], a["sample_type"], a["col_check"]}}
		for _, x := range r.Spotify {
			source := a["sample_only"]
			for _, s := range r.Servers {
				if slices.Contains(s.SNINames, x.Host) {
					source = a["name_sni"]
					break
				}
				if s.Name == x.Host && s.NameFrom == "cache" {
					source = a["name_cache"]
				}
			}
			kind, result := a["sample_https"], a["https_"+x.Result]
			if x.Cover {
				kind, result = a["sample_cover"], a["image_"+x.Result]
			}
			if x.Status > 0 {
				result += fmt.Sprintf(" · HTTP %d", x.Status)
			}
			v.Rows = append(v.Rows, []string{x.Host, source, kind, result})
		}
		tables = append(tables, v)
	}
	if r.Capture != "" {
		v := &AppTable{Title: a["capture_names"], Note: a["capture_"+r.Capture], Columns: []string{a["col_server"], a["col_addr"], a["domain_source"]}}
		for _, s := range r.Servers {
			addr := probe.ServerAddr(s.IP, s.Port)
			for _, n := range s.SNINames {
				v.Rows = append(v.Rows, []string{n, addr, a["name_sni"]})
			}
			if s.NameFrom == "cache" {
				v.Rows = append(v.Rows, []string{s.Name, addr, a["name_cache"]})
			}
		}
		if r.Capture == "ok" && len(v.Rows) == 0 {
			v.Summary = []string{a["capture_empty"]}
		}
		tables = append(tables, v)
	}
	return tables
}
