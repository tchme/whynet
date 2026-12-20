package rules_test

import (
	"testing"

	"whynet/locales"
	"whynet/rules"
)

func TestToolRules(t *testing.T) {
	rs, err := rules.LoadTools()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range rs {
			d := tx.ToolDiagnoses[rule.ID]
			if rule.When["tool"] == nil || d.Explain == "" || d.Title == "" || d.Advice == "" {
				t.Errorf("%s missing scope or diagnosis %s", lang, rule.ID)
			}
		}
	}
	for _, c := range []struct {
		kind, want string
		keys       []string
	}{
		{"monitor", "watch_quiet", nil},
		{"monitor", "watch_local", []string{"watch.local", "watch.external"}},
		{"monitor", "watch_gateway", []string{"watch.external", "watch.gateway", "watch.repeated"}},
		{"monitor", "watch_pattern", []string{"watch.external", "watch.repeated"}},
		{"monitor", "watch_pair", []string{"watch.external"}},
		{"monitor", "watch_dns", []string{"watch.dns"}},
		{"monitor", "watch_service_problem", []string{"watch.service_alone", "watch.service_errors"}},
		{"monitor", "watch_service_error", []string{"watch.service_errors"}},
		{"monitor", "watch_service_partial", []string{"watch.service_partial"}},
		{"monitor", "watch_incomplete", []string{"watch.partial"}},
		{"journal", "log_quiet", []string{"log.connected", "log.wake", "watch.external"}},
		{"journal", "log_reset", []string{"log.detached", "log.reset"}},
		{"journal", "log_driver", []string{"log.start_error"}},
		{"journal", "log_dhcp", []string{"log.dhcp", "log.partial"}},
		{"journal", "log_resume", []string{"log.after_wake", "log.detached"}},
		{"journal", "log_link", []string{"log.detached"}},
		{"journal", "log_dns", []string{"log.dns_timeout"}},
		{"journal", "log_incomplete", []string{"log.partial"}},
		{"series", "series_limited", []string{"series.partial", "series.limited"}},
		{"series", "series_unsupported", []string{"series.partial", "series.head"}},
		{"series", "series_incomplete", []string{"series.partial"}},
		{"series", "series_failed", []string{"series.errors"}},
		{"series", "series_split", []string{"series.answered", "series.errors", "series.split"}},
		{"series", "series_mixed", []string{"series.errors", "series.answered"}},
		{"series", "series_ok", []string{"series.answered"}},
	} {
		f := map[string]string{"tool": c.kind}
		for _, k := range c.keys {
			f[k] = "true"
		}
		if got := rules.Match(rs, f); got.ID != c.want {
			t.Errorf("%v => %+v want %s", f, got, c.want)
		}
	}
}
