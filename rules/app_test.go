package rules_test

import (
	"regexp"
	"testing"

	"whynet/locales"
	"whynet/rules"
)

func TestAppMatch(t *testing.T) {
	rs, err := rules.LoadApp()
	if err != nil {
		t.Fatal(err)
	}
	base := map[string]string{"local.net": "ok", "local.dpi_tool": "none", "app.servers": "5", "app.checked": "5"}
	with := func(kv ...string) map[string]string {
		f := map[string]string{}
		for k, v := range base {
			f[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			f[kv[i]] = kv[i+1]
		}
		return f
	}
	blocked := []string{"app.blocked", "true"}
	cases := []struct {
		facts map[string]string
		want  string
	}{
		{base, "app_ok"},
		{with("app.download", "recorded"), "app_download_steady"},
		{with("app.download", "declined", "app.download_limited", "true"), "app_download_limited"},
		{with("app.download_drop", "true"), "app_download_drop"},
		{with("app.download_drop", "true", "app.download_cpu", "true"), "app_download_cpu"},
		{with("app.download_drop", "true", "app.download_disk", "true", "app.download_cpu", "true"), "app_download_disk"},
		{with("app.download_disk", "true", "app.lossy", "true"), "app_lossy"},
		{with("app.timeline", "true", "app.timeline_pairs", "0"), "app_timeline_missing"},
		{with("app.profile", "steam", "app.timeline_cached", "true", "app.marked", "true"), "app_timeline_cached"},
		{with("app.profile", "steam", "app.timeline_cached", "true", "app.window_slow", "true"), "app_window_slow"},
		{with("app.profile", "steam", "app.image_invalid", "true"), "app_steam_image"},
		{with("app.profile", "steam", "app.image_invalid", "true", "app.lossy", "true"), "app_lossy"},
		{with("app.profile", "steam", "app.icon", "missing", "app.icon_remote", "failed"), "app_steam_fetch"},
		{with("app.profile", "steam", "app.hero", "missing", "app.hero_remote", "http"), "app_steam_fetch"},
		{with("app.profile", "steam", "app.icon", "missing", "app.hero_remote", "http"), "app_ok"},
		{with("app.profile", "steam", "app.hero", "missing", "app.hero_remote", "unknown", "app.marked", "true"), "app_delay_unclear"},
		{with("app.marked", "true"), "app_delay_unclear"},
		{with("app.window_slow", "true"), "app_window_slow"},
		{with("app.window_slow", "true", "app.servers", "0", "app.checked", "0"), "app_window_slow"},
		{with("app.profile", "steam", "app.web_error_near_mark", "true"), "app_steam_web"},
		{with("app.profile", "discord", "app.web_error_near_mark", "true"), "app_ok"},
		{with("app.window_slow", "true", "app.incomplete", "true"), "app_incomplete"},
		{with("app.window_slow", "true", "app.udp_freezes", "true"), "app_udp_freezes"},
		{with("app.window_slow", "true", "app.marked", "true", "app.lossy", "true"), "app_lossy"},
		{with("app.servers", "0", "app.checked", "0"), "app_no_traffic"},
		{with(append(blocked, "app.sni", "true")...), "app_blocked_name"},
		{with(append(blocked, "app.maybe", "true")...), "app_blocked_maybe"},
		{with(append(blocked, "app.unreachable", "true")...), "app_unreachable"},
		// cut by name outranks "no answer" when both are seen
		{with(append(blocked, "app.sni", "true", "app.unreachable", "true")...), "app_blocked_name"},
		{with(append(blocked, "app.sni", "true", "app.blocked_fakeip", "true")...), "app_router_path"},
		{with(append(blocked, "app.sni", "true", "local.dpi_tool", "several")...), "app_dpi_conflict"},
		{with(append(blocked, "app.sni", "true", "local.dpi_tool", "zapret", "local.dpi_game_filter", "all", "local.dpi_ipset_filter", "none", "app.game_ports", "true")...), "app_game_filter_none"},
		{with(append(blocked, "app.sni", "true", "local.dpi_tool", "zapret", "app.dpi_unlisted", "true")...), "app_dpi_not_listed"},
		{with(append(blocked, "app.sni", "true", "local.dpi_tool", "goodbyedpi")...), "app_dpi_fails"},
		{with("app.lossy", "true"), "app_lossy"},
		{with("app.program_trouble", "true"), "app_flaky"},
		// UDP: off by default (no facts); recorded adds its own verdicts after the TCP ones
		{with("app.servers", "0", "app.checked", "0", "app.udp", "declined"), "app_no_traffic"},
		{with("app.servers", "0", "app.checked", "0", "app.udp", "recorded", "app.udp_servers", "0"), "app_no_traffic_any"},
		{with("app.udp", "recorded", "app.udp_servers", "3", "app.udp_main_noreply", "true", "app.udp_stopped", "0"), "app_udp_no_reply"},
		{with("app.servers", "0", "app.checked", "0", "app.udp", "recorded", "app.udp_servers", "1", "app.udp_main_noreply", "true"), "app_udp_no_reply"},
		{with("app.udp", "recorded", "app.udp_servers", "2", "app.udp_freezes", "true", "app.udp_stopped", "0"), "app_udp_freezes"},
		{with("app.udp", "recorded", "app.udp_servers", "2", "app.udp_stopped", "1"), "app_udp_stopped"},
		{with("app.udp", "recorded", "app.udp_servers", "2", "app.udp_stopped", "0", "app.udp_freezes", "false"), "app_udp_partial"},
		{with("app.udp", "recorded", "app.udp_servers", "1", "app.udp_stopped", "0", "app.udp_confirmed", "true"), "app_udp_ok"},
		{with("app.incomplete", "true", "app.checked", "2"), "app_incomplete"},
		{with("app.udp", "recorded", "app.udp_servers", "2", "app.udp_main_noreply", "true", "app.sni", "true", "app.blocked", "true"), "app_blocked_name"},
	}
	for _, c := range cases {
		if got := rules.Match(rs, c.facts); got.ID != c.want {
			t.Errorf("facts %v: got %s, want %s", c.facts, got.ID, c.want)
		}
	}
	// The site rules never fire on an app check's facts.
	site, _, _ := rules.Load()
	if got := rules.Match(site, with(append(blocked, "app.sni", "true")...)); got.ID != "unknown" {
		t.Errorf("site rules matched app facts: %s", got.ID)
	}
}

func TestAppRulesAndTextsAgree(t *testing.T) {
	rs, err := rules.LoadApp()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := locales.Load("ru")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, r := range rs {
		used[r.ID] = true
		if _, ok := tx.AppDiagnoses[r.ID]; !ok {
			t.Errorf("app rule %s has no text in ru.yaml", r.ID)
		}
	}
	placeholder := regexp.MustCompile(`\{([a-z_.]+)\}`)
	known := regexp.MustCompile(`^(host|(app|local)\.[a-z_]+)$`)
	for id, d := range tx.AppDiagnoses {
		if !used[id] {
			t.Errorf("app text %s has no rule", id)
		}
		if d.Title == "" || d.Explain == "" || d.Advice == "" {
			t.Errorf("app text %s is incomplete", id)
		}
		for _, m := range placeholder.FindAllStringSubmatch(d.Explain+d.Advice, -1) {
			if !known.MatchString(m[1]) {
				t.Errorf("app text %s: unknown placeholder {%s}", id, m[1])
			}
		}
	}
	if last := rs[len(rs)-1]; last.ID != "unknown" || len(last.When) != 0 {
		t.Errorf("the last app rule must be the unconditional unknown, got %+v", last)
	}
	for _, id := range []string{"record", "names", "check"} {
		if tx.Steps[id].Name == "" || tx.Steps[id].What == "" {
			t.Errorf("step %s has no text", id)
		}
	}
}
