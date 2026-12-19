package rules_test

import (
	"testing"
	"whynet/locales"
	"whynet/rules"
)

func TestLoadRules(t *testing.T) {
	rs, err := rules.LoadLatency()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			d := tx.LoadDiagnoses[r.ID]
			if d.Title == "" || d.Explain == "" || d.Advice == "" {
				t.Fatalf("missing %s %s", lang, r.ID)
			}
		}
	}
	for _, c := range []struct{ down, up, router, want string }{
		{"similar", "similar", "", "load_close"}, {"higher", "higher", "", "load_both"}, {"higher", "similar", "", "load_down"},
		{"", "higher", "", "load_up"}, {"higher", "similar", "higher", "load_gateway"}, {"mixed", "similar", "", "load_partial"}, {"", "similar", "", "load_partial"},
	} {
		v := rules.Match(rs, map[string]string{"load.download": c.down, "load.upload": c.up, "load.download_router": c.router})
		if v.ID != c.want {
			t.Fatal(c, v)
		}
	}
}
