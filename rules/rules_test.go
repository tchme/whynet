package rules_test

import (
	"regexp"
	"strings"
	"testing"

	"whynet/locales"
	"whynet/rules"
)

// Cases the lab can't produce cheaply: facts straight into the rules.
func TestMatch(t *testing.T) {
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]string{"local.net": "ok", "dns.system": "ok", "dns.doh": "ok", "dns.match": "same", "tcp.status": "ok", "tls.status": "ok", "http.class": "2xx", "http.status": "200"}
	with := func(kv ...string) map[string]string {
		f := map[string]string{}
		for k, v := range ok {
			f[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			f[kv[i]] = kv[i+1]
		}
		return f
	}
	forbidden := func(kv ...string) map[string]string {
		defaults := []string{"http.class", "4xx", "http.status", "403", "http.challenge", "true", "br.status", "ok"}
		return with(append(defaults, kv...)...)
	}
	cases := []struct {
		facts map[string]string
		want  string
	}{
		{ok, "all_ok"},
		{with("br.status", "off"), "http_reached"},
		{with("br.status", "unavailable"), "http_reached"},
		{with("br.status", "error"), "http_reached"},
		{with("local.net", "none"), "no_internet"},
		{with("local.hosts_entry", "true"), "all_ok"},
		{with("local.hosts_entry", "true", "dns.match", "differ", "tls.alt", "ok", "br.status", "off"), "http_reached"},
		{with("local.hosts_entry", "true", "dns.match", "differ", "tls.status", "skip", "tcp.status", "refused", "tls.alt", "ok"), "hosts_entry"},
		{with("local.hosts_entry", "true", "dns.match", "differ", "tls.status", "cert_name", "tls.alt", "ok"), "hosts_entry"},
		{with("local.hosts_entry", "true", "tls.status", "cert_expired", "local.clock", "wrong"), "clock_wrong"},
		{with("local.hosts_entry", "true", "http.class", "5xx", "http.status", "503"), "server_broken"},
		{with("local.clock", "wrong", "tls.status", "cert_expired"), "clock_wrong"},
		{with("tls.status", "cert_expired"), "bad_certificate"},
		{with("http.class", "4xx", "http.status", "451", "http.geo", "true"), "geo_blocked"},
		{with("http.class", "4xx", "http.status", "429"), "rate_limited"},
		{with("tls.status", "timeout", "tls.control", "closed", "http.class", "fail", "http.status", "timeout"), "sni_suspected"},
		{with("tls.status", "reset", "tls.control", "closed", "http.stub", "true"), "isp_stub"},                     // ER-Telecom: linkedin.com
		{with("tls.status", "eof", "tls.control", "closed", "http.class", "fail", "http.status", "eof"), "unknown"}, // closes every name: not DPI
		{with("tls.intercepted", "true"), "https_intercepted"},
		{with("local.proxy", "on"), "all_ok"},
		{with("br.problem", "true", "br.worst", "quic"), "unknown"},
		{with("br.visible", "true", "br.status", "ok", "br.requests", "0"), "unknown"},
		{with("http.class", "3xx", "http.status", "307", "http.redirect_blocked", "true", "local.proxy", "on", "br.status", "off"), "unknown"},
		{with("http.class", "4xx", "http.status", "403", "http.challenge", "true"), "bot_check"},
		{with("dns.system", "nxdomain", "dns.doh", "unavailable", "tcp.status", "skip", "tls.status", "skip"), "no_such_site"},
		{with("dns.system", "timeout", "dns.doh", "unavailable", "tcp.status", "skip", "tls.status", "skip"), "no_internet"},
		{with("dns.system", "nxdomain"), "dns_blocked"},
		{with("tls.status", "alert"), "unknown"},
		// behind a fake-ip router: the name is cut, the path works; a stub page still says more
		{with("dns.match", "fakeip", "tls.status", "timeout", "tls.control", "ok", "http.status", "timeout", "http.class", "fail"), "sni_blocked_router"},
		{with("dns.match", "fakeip", "tls.status", "timeout", "tls.control", "ok", "http.stub", "true"), "isp_stub"},
		{with("dns.match", "fakeip", "tls.status", "timeout", "tls.control", "failed"), "proxy_path_broken"},
		// DPI-bypass tools: a cut with a tool running is about the tool first
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "several"), "dpi_conflict"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "zapret", "local.dpi_listed", "false"), "dpi_not_listed"},
		{with("tls.status", "timeout", "tls.control", "failed", "local.dpi_tool", "zapret", "local.dpi_listed", "true"), "dpi_strategy_fails"},
		{with("tls.status", "eof", "local.dpi_tool", "goodbyedpi"), "dpi_strategy_fails"},
		// the ordinary way is cut, but the same address answers over HTTP/3 with the site's own certificate
		{with("dns.match", "differ", "tls.alt", "ok", "tls.status", "reset", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("dns.match", "differ", "tls.alt", "ok", "tcp.status", "timeout", "tls.status", "skip", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tls.status", "timeout", "tls.control", "closed", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tls.status", "timeout", "tls.control", "failed", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tls.status", "eof", "tls.control", "ok", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tcp.status", "timeout", "tls.status", "skip", "quic.status", "ok"), "tcp_cut_h3_ok"},
		{with("tls.status", "eof", "tls.control", "closed", "http.class", "fail", "http.status", "eof", "quic.status", "ok"), "unknown"}, // closes every name: not a block
		// what already named a cause keeps winning
		{with("tls.status", "reset", "tls.control", "closed", "http.stub", "true", "quic.status", "ok"), "isp_stub"},
		{with("dns.match", "fakeip", "tls.status", "timeout", "tls.control", "ok", "quic.status", "ok"), "sni_blocked_router"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "zapret", "local.dpi_listed", "false", "quic.status", "ok"), "dpi_not_listed"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "none", "local.dpi_installed", "true", "quic.status", "ok"), "dpi_off"},
		{with("local.hosts_entry", "true", "dns.match", "differ", "tls.alt", "ok", "tls.status", "reset", "quic.status", "ok"), "hosts_entry"},
		// no proof from QUIC: the verdict stays what the ordinary way says
		{with("dns.match", "differ", "tls.alt", "ok", "tls.status", "reset", "quic.status", "silent", "quic.port", "open"), "dns_spoofed"},
		{with("dns.match", "differ", "tls.alt", "ok", "tls.status", "reset"), "dns_spoofed"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "silent"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "unknown"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "closed"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "cert_name"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "error"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "quic.status", "skip"), "sni_blocked"},
		{with("quic.status", "silent", "quic.offered", "true"), "all_ok"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "none", "local.dpi_installed", "true"), "dpi_off"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "none", "local.dpi_installed", "false"), "sni_blocked"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "unknown", "local.dpi_installed", "true"), "sni_blocked"}, // not seen is not off
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "zapret", "local.dpi_listed", "excluded"), "dpi_strategy_fails"},
		{with("local.dpi_tool", "zapret", "local.dpi_listed", "true"), "all_ok"},
		// not listed by name, but by address (a Cloudflare range in ipset-all.txt): the strategy is at fault
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "zapret", "local.dpi_listed", "false", "tcp.dpi_ipset", "true"), "dpi_strategy_fails"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "zapret", "local.dpi_listed", "false", "tcp.dpi_ipset", "false"), "dpi_not_listed"},
		// the handshake passes, the request is reset (live, Flex Ltd. 2026-11-16)
		{with("http.status", "reset", "http.class", "fail", "local.dpi_tool", "none"), "cut_midway"},
		{with("http.status", "reset", "http.class", "fail", "local.dpi_tool", "zapret", "local.dpi_listed", "false", "tcp.dpi_ipset", "true"), "dpi_strategy_fails"},
		{with("http.status", "reset", "http.class", "fail", "local.dpi_tool", "zapret", "local.dpi_listed", "false", "tcp.dpi_ipset", "false"), "dpi_not_listed"},
		// whynet's request passed (an anti-bot page), the browser's was reset: never "all fine"
		{with("http.challenge", "true", "br.status", "nav_failed", "br.error", "net::ERR_CONNECTION_RESET"), "cut_midway"},
		{with("http.challenge", "true", "br.status", "nav_failed", "br.error", "net::ERR_CONNECTION_RESET", "local.dpi_tool", "zapret", "local.dpi_listed", "false"), "dpi_not_listed"},
		{with("br.status", "nav_failed", "br.error", "net::ERR_NAME_NOT_RESOLVED"), "unknown"},
		// a dead system proxy: the direct way works, the browser can't get out (was "unknown")
		{with("local.proxy", "on", "br.status", "nav_failed", "br.error", "net::ERR_PROXY_CONNECTION_FAILED"), "proxy_in_way"},
		{with("local.proxy", "on", "tls.intercepted", "true"), "https_intercepted"},
		// the page shows late or never; a blocked content server explains more and wins
		{with("br.status", "ok", "br.slow_load", "true", "br.dom_s", "12.4"), "page_slow"},
		{with("br.status", "ok", "res.worst", "ip", "res.image_fail_both", "true", "res.image_alt_clean", "true"), "content_image_dns"},
		{with("br.status", "ok", "res.worst", "ip", "res.image_alt_clean", "true"), "content_blocked"},
		{with("br.status", "ok", "br.worst", "timeout", "res.image_fail_both", "true"), "content_flaky"},
		{with("br.status", "ok", "br.antibot", "true", "res.image_fail_both", "true", "res.image_alt_clean", "true"), "bot_check"},
		{with("br.status", "ok", "br.loaded", "false", "br.dom_s", "20+"), "page_slow"},
		{with("br.status", "ok", "br.loaded", "false", "br.dom_s", "20+", "own.failed", "true"), "own_failed"},
		{with("br.loaded", "false", "res.worst", "sni"), "content_blocked"},
		{with("br.status", "ok", "br.blank", "true"), "page_blank"},
		{with("br.status", "ok", "br.blank", "true", "res.startup_script", "true", "res.retry_file", "example.com/app.js"), "page_script"},
		{with("br.status", "ok", "br.blank", "true", "res.startup_script", "true", "res.stall", "true", "res.stall_hosts", "example.com"), "content_stall"},
		{with("br.status", "ok", "br.blank", "true", "br.antibot", "true"), "bot_check"},
		{with("br.status", "unavailable", "br.blank", "true"), "http_reached"},
		// the site's own block page outranks timings: it already says why
		{with("http.challenge", "true", "br.antibot", "true", "br.slow_load", "true"), "bot_check"},
		{with("br.blocked_page", "true", "br.page_title", "Похоже, нет соединения", "br.visible", "true"), "site_blocks_you"},
		// A direct 403 and a browser response are separate observations. Older records lack br.document.
		{forbidden("br.visible", "true", "br.main_response", "true", "br.requests", "903", "br.failed", "3"), "browser_ok"},
		{forbidden("br.visible", "true"), "unknown"},
		{forbidden("br.status", "off", "http.challenge", "false"), "unknown"},
		{forbidden("br.status", "empty", "br.visible", "true"), "browser_empty"},
		{forbidden("br.document", "complete"), "browser_document"},
		{forbidden("br.document", "complete", "br.visible", "true", "br.main_response", "true", "http.challenge", "false"), "browser_document"},
		{forbidden("br.document", "complete", "br.visible", "true", "br.main_response", "true", "br.antibot", "true"), "bot_check"},
		{forbidden("br.document", "complete", "br.problem", "true"), "unknown"},
		{forbidden("br.document", "complete", "br.blank", "true"), "unknown"},
		{forbidden("br.document", "complete", "br.loaded", "false"), "page_slow"},
		{forbidden("br.document", "complete", "br.slow_load", "true", "br.dom_s", "12.4"), "page_slow"},
		{forbidden("br.document", "complete", "br.slow_load", "true", "own.failed", "true"), "page_slow"},
		// A missing DOM event cannot turn an incomplete response or HTTP refusal into a slow page.
		{forbidden("br.document", "incomplete", "br.loaded", "false"), "unknown"},
		{forbidden("br.document", "incomplete", "br.loaded", "false", "br.dom_s", "20+"), "unknown"},
		{forbidden("br.document", "denied", "br.loaded", "false"), "browser_denied"},
		{forbidden("br.document", "denied", "br.slow_load", "true"), "browser_denied"},
		{forbidden("br.document", "complete", "br.loaded", "false", "br.worst", "http_403"), "browser_script_denied"},
		{forbidden("br.document", "incomplete", "br.loaded", "false", "own.failed", "true"), "own_failed"},
		{forbidden("br.document", "denied", "br.loaded", "false", "transfer.quic", "true"), "quic_transfer"},
		{forbidden("br.document", "denied", "br.loaded", "false", "res.worst", "sni"), "content_blocked"},
		{forbidden("br.document", "complete", "res.incomplete", "true"), "unknown"},
		{forbidden("br.document", "complete", "br.worst", "reset"), "content_flaky"},
		{forbidden("br.document", "incomplete"), "unknown"},
		{forbidden("br.document", "incomplete", "br.visible", "true"), "unknown"},
		{forbidden("br.document", "denied"), "browser_denied"},
		{forbidden("br.document", "denied", "br.visible", "true"), "browser_denied"},
		{forbidden("br.document", "complete", "br.problem", "true", "br.worst", "http_403"), "browser_script_denied"},
		{forbidden("br.document", "denied", "own.failed", "true"), "own_failed"},
		{forbidden("br.document", "complete", "br.worst", "http_403", "transfer.quic", "true"), "quic_transfer"},
		{with("br.status", "ok", "br.document", "denied"), "browser_denied"},
		{with("br.status", "ok", "br.blank", "true", "br.document", "denied"), "browser_denied"},
		{with("br.status", "ok", "br.blank", "true", "br.document", "denied", "res.startup_script", "true"), "browser_denied"},
		{with("br.status", "ok", "br.blank", "true", "br.document", "complete", "br.problem", "true", "br.worst", "http_403"), "page_blank"},
		{with("br.status", "ok", "br.document", "incomplete", "res.browser_dead", "true"), "unknown"},
		{with("br.status", "ok", "br.document", "complete", "br.worst", "http_403"), "browser_script_denied"},
		{with("br.status", "ok", "br.worst", "http_503"), "browser_script_unavailable"},
		{with("br.status", "ok", "br.worst", "http_503", "br.document", "denied"), "browser_denied"},
		{with("br.status", "ok", "br.worst", "http_503", "br.document", "incomplete"), "unknown"},
		{with("br.status", "ok", "br.worst", "http_503", "own.failed", "true"), "own_failed"},
		{with("br.status", "ok", "br.worst", "http_503", "transfer.quic", "true"), "quic_transfer"},
		// files that came late: where the time went decides the advice; failures outrank lateness
		{with("br.late", "true", "br.late_phase", "connect"), "content_late_loss"},
		{with("br.late", "true", "br.late_phase", "tls"), "content_late_loss"},
		{with("br.late", "true", "br.late_phase", "none", "res.lossy", "true", "res.late_lossy", "true"), "content_late_loss"},
		{with("br.late", "true", "br.late_phase", "wait"), "content_late_server"},
		{with("br.late", "true", "br.late_phase", "download"), "content_late"},
		{with("br.late", "true", "br.late_phase", "none", "res.lossy", "true"), "content_late"}, // the lossy server is another one
		{with("br.late", "true", "br.late_phase", "connect", "res.worst", "sni"), "content_blocked"},
		{with("br.late", "true", "br.late_phase", "wait", "res.browser_dead", "true"), "content_late_server"},
		{with("res.browser_dead", "true", "br.worst", "dns"), "all_ok"},
		// dzen.ru, live 2026-11-16: everything loaded, privacy-cs.mail.ru lost 3 of 5 connects
		{with("br.status", "ok", "res.lossy", "true", "res.lossy_hosts", "privacy-cs.mail.ru", "res.lossy_lost", "3", "res.lossy_tries", "5"), "content_lossy"},
		// the person's own browser record: what it stopped or broke outranks whynet's own "fine" or "lossy";
		// a network verdict from whynet's check still wins
		{with("res.lossy", "true", "own.blocked", "true", "own.blocked_site", "true", "own.failed", "true"), "own_blocked"},
		{with("transfer.quic", "true", "own.failed", "true", "quic.status", "ok"), "quic_transfer"},
		{with("br.status", "empty", "br.visible", "true"), "browser_empty"},
		{with("own.blocked", "true", "own.failed", "true"), "own_failed"},
		{with("own.blocked", "true", "own.late", "true"), "own_late"},
		{with("own.blocked", "true"), "own_blocked_ads"},
		{with("res.lossy", "true", "own.clean", "true"), "own_clean"},
		{with("tls.status", "reset", "tls.control", "ok", "local.dpi_tool", "none", "local.dpi_installed", "false", "own.blocked_site", "true"), "sni_blocked"},
		{with("res.worst", "sni", "own.clean", "true"), "content_blocked"},
		{with("br.late", "true", "br.late_phase", "connect", "own.clean", "true"), "own_clean"},
	}
	for _, c := range cases {
		if got := rules.Match(rs, c.facts); got.ID != c.want {
			t.Errorf("%v: got %s, want %s", c.facts, got.ID, c.want)
		}
	}
}

func TestBrowserAccessTexts(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"browser_document", "browser_denied", "browser_script_denied"} {
			d := tx.Diagnoses[id]
			if !strings.Contains(d.Title+d.Explain, "403") || d.Advice == "" {
				t.Errorf("%s %s: missing HTTP status or advice", lang, id)
			}
		}
		d := tx.Diagnoses["bot_check"]
		note := tx.Note(map[string]string{"br.antibot": "true"}, true)
		if note == "" || strings.Contains(strings.ToLower(d.Explain+d.Advice+note), "vpn") {
			t.Errorf("%s: a challenge alone cannot identify a VPN problem", lang)
		}
		// A compatible rule set can choose page_slow without a measured DOM time.
		missing := map[string]string{"br.document": "incomplete", "br.loaded": "false"}
		slow := tx.SiteDiagnosis("page_slow", missing)
		missingNote := tx.Note(missing, true)
		if text := slow.Title + slow.Explain + slow.Advice + missingNote; strings.Contains(text, "{") || strings.Contains(text, "20+") {
			t.Errorf("%s: displayed a missing time: %s", lang, text)
		}
		if measured := tx.Note(map[string]string{"br.slow_load": "true", "br.dom_s": "12.4"}, true); !strings.Contains(measured, "12.4") {
			t.Errorf("%s: missing measured duration: %s", lang, measured)
		}
		fileNote := tx.Note(map[string]string{
			"br.blank": "true", "br.problem": "true", "br.worst": "http_403", "br.failed_hosts": "assets.example",
			"br.failed": "0", "br.requests": "2",
		}, true)
		if !strings.Contains(fileNote, "403") || !strings.Contains(fileNote, "assets.example") || strings.Contains(fileNote, "{") {
			t.Errorf("%s: missing file refusal details: %s", lang, fileNote)
		}
		// In a visible window, a .js URL alone cannot tell what requested the file.
		file := tx.Diagnoses["browser_script_denied"]
		script := map[string]string{"ru": "скрипт", "en": "script"}[lang]
		if strings.Contains(strings.ToLower(file.Title+fileNote), script) || !strings.Contains(strings.ToLower(file.Explain), script) {
			t.Errorf("%s: mention a possible script only in the explanation", lang)
		}
	}
}

// The built-in ad list catches ads and spares content servers seen in real checks.
func TestAdList(t *testing.T) {
	_, m, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.AdSet) < 10000 {
		t.Fatalf("ad list has %d domains", len(m.AdSet))
	}
	for _, ad := range []string{"securepubads.g.doubleclick.net", "mc.yandex.ru", "www.googletagmanager.com", "x.top-fwz1.mail.ru",
		"eu-us-apac.consentmanager.net"} {
		if !m.IsAd(ad) {
			t.Errorf("%s should be an ad server", ad)
		}
	}
	for _, content := range []string{"i.ytimg.com", "fonts.gstatic.com", "yastatic.net", "habrastorage.org", "cdn2.ozone.ru", "redirector.googlevideo.com", "yandex.ru"} {
		if m.IsAd(content) {
			t.Errorf("%s is content, not ads", content)
		}
	}
}

// Every rule has texts, every text has a rule, every placeholder is a fact or "host".
func TestRulesAndTextsAgree(t *testing.T) {
	rs, _, err := rules.Load()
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
		if _, ok := tx.Diagnoses[r.ID]; !ok {
			t.Errorf("rule %s has no text in ru.yaml", r.ID)
		}
	}
	placeholder := regexp.MustCompile(`\{([a-z_.]+)\}`)
	known := regexp.MustCompile(`^(host|transfer\.(hosts|errors|rtos)|(local|dns|tcp|tls|http|br|res|quic|own)\.[a-z_]+)$`)
	for id, d := range tx.Diagnoses {
		if !used[id] {
			t.Errorf("text %s has no rule", id)
		}
		if d.Title == "" || d.Explain == "" || d.Advice == "" {
			t.Errorf("text %s is incomplete", id)
		}
		for _, m := range placeholder.FindAllStringSubmatch(d.Explain+d.Advice, -1) {
			if !known.MatchString(m[1]) {
				t.Errorf("text %s: unknown placeholder {%s}", id, m[1])
			}
		}
	}
	if last := rs[len(rs)-1]; last.ID != "unknown" || len(last.When) != 0 {
		t.Errorf("the last rule must be the unconditional unknown, got %+v", last)
	}
}

// Flowseal 2.0.0 and later run winws2.exe, the older builds winws.exe.
func TestZapretProcesses(t *testing.T) {
	_, m, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, exe := range []string{"winws.exe", "winws2.exe"} {
		if m.DPIProcesses[exe] != "zapret" {
			t.Errorf("%s is not known as zapret", exe)
		}
	}
}
