package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/internal/rulepack"
	"whynet/rules"
)

func TestOfflineRuleManagement(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.ctx = t.Context()
	a.bundles = rulepack.New(a.diagnoses.Catalog, "", "", "")
	if view := a.RuleStatus(); view.Provider != "" || view.Revision != 0 || view.Offered != 0 {
		t.Fatal(view)
	}
	if _, err := a.CheckRuleUpdates(); err == nil || err.Error() != a.t.UI["rules_unavailable"] || a.running {
		t.Fatal(err)
	}
	if _, err := a.InstallRules(1); err == nil || a.running {
		t.Fatal("installed without a candidate")
	}

	key, sign, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	base := a.diagnoses.Catalog
	dir := t.TempDir()
	a.bundles = rulepack.New(base, filepath.Join(dir, "rules.json"), hex.EncodeToString(key), "https://example.com/v1.json")
	now := time.Now().Add(-time.Minute)
	msg, err := rulepack.Prepare("rules", 17, now, now.Add(time.Hour), base)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := rulepack.Seal(msg, ed25519.Sign(sign, msg), key, now, base)
	if err != nil {
		t.Fatal(err)
	}
	a.candidate, err = a.bundles.Inspect(raw, a.diagnoses, now)
	if err != nil {
		t.Fatal(err)
	}
	first := siteFixture(false)
	a.finishSite(first)
	before, err := a.Report("site", true)
	if err != nil {
		t.Fatal(err)
	}
	if view := a.RuleStatus(); view.Provider != "example.com" || view.Offered != 17 || view.Revision != 0 {
		t.Fatal(view)
	}
	if _, err := a.InstallRules(18); err == nil || a.candidate.Revision != 17 {
		t.Fatal("accepted wrong revision")
	}
	a.running = true
	if _, err := a.InstallRules(17); err == nil || err.Error() != a.t.UI["busy"] {
		t.Fatal("allowed install during check")
	}
	if _, err := a.CheckRuleUpdates(); err == nil || err.Error() != a.t.UI["busy"] {
		t.Fatal("allowed request during check")
	}
	a.running = false
	if view, err := a.InstallRules(17); err != nil || view.Revision != 17 || view.Offered != 0 || view.Previous != 0 {
		t.Fatal(view, err)
	}
	if after, err := a.Report("site", true); err != nil || after != before {
		t.Fatal("install changed an old report", err)
	}
	for _, group := range [][]rules.Rule{a.diagnoses.Site, a.diagnoses.Sites, a.diagnoses.App, a.diagnoses.Live} {
		if rules.Match(group, nil).Revision != 17 {
			t.Fatal("mixed rules")
		}
	}
	for _, r := range a.healthRules {
		if r.Revision != 0 {
			t.Fatal("changed health rules")
		}
	}
	next, err := a.repeatSite(func(string) (*probe.Result, error) { return siteFixture(true), nil })
	if err != nil || !strings.Contains(next.CompareNote, a.t.UI["compare_rules_note"]) {
		t.Fatal("no rule change warning", err)
	}
	saved, err := a.Report("site", true)
	if err != nil || !strings.Contains(saved, `"rule_revision": 17`) || !strings.Contains(saved, "Версия 17") || strings.Contains(saved, "/v1.json") {
		t.Fatal("missing or unsafe provenance", err)
	}
	if _, err := a.RollbackRules(17, 15); err == nil || a.diagnoses.Revision != 17 {
		t.Fatal("silently changed the rollback revision")
	}
	if v, err := a.RollbackRules(17, 0); err != nil || v.Revision != 0 || v.Warning {
		t.Fatal(v, err)
	}
	if after, err := a.Report("site", true); err != nil || after != saved {
		t.Fatal("rollback changed a previous report")
	}
	if v, err := a.SetLanguage("en"); err != nil || !strings.Contains(v.Site.CompareNote, "different rules") {
		t.Fatal(err)
	}
	if after, err := a.Report("site", true); err != nil || !strings.Contains(after, "Revision 17") {
		t.Fatal("translated report lost its original rules")
	}
}

func TestRulesExpireBetweenChecksAndKeepOldRows(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.diagnoses.Revision = 42
	a.diagnoses.Expires = time.Now().Add(-time.Minute)
	a.lastSites = &probe.SitesResult{
		Sites: []probe.SiteCheck{{Host: "example.com", Check: &probe.Result{Steps: []probe.Step{{ID: "local", Facts: map[string]string{"local.net": "none"}}}}}},
	}
	a.sitesVerdict = rules.Verdict{ID: "sites_ok", Confidence: "high", Revision: 42}
	a.sitesVerdicts = map[string]rules.Verdict{"example.com": {ID: "http_reached", Confidence: "high", Revision: 42}}
	v, err := a.SetLanguage("en")
	if err != nil || a.diagnoses.Revision != 0 || v.Sites.Rows[0].Text != a.texts().SiteRow("http_reached") {
		t.Fatal("reinterpreted a previous list", err)
	}
}
