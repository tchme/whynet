package rules

import (
	"slices"
	"strconv"
	"strings"

	"whynet/internal/probe"
)

// Site verdicts that mean the site opened, and those with evidence of a block. Not the DPI-bypass
// verdicts dpi_strategy_fails and dpi_conflict: there the bypass itself may be what breaks the site.
var (
	siteOK  = []string{"http_reached", "all_ok", "bot_check", "https_intercepted"}
	siteCut = []string{"isp_stub", "isp_stub_maybe", "dns_spoofed", "dns_blocked", "sni_blocked",
		"sni_blocked_router", "sni_suspected", "cut_midway", "dpi_off"}
)

// JudgeSites gives every finished site its verdict by the ordinary site rules, sums the verdicts up
// as the "sites" step of res, and returns the overall verdict. Call it once per result.
// The map is keyed by host and has no entry for an unfinished site: its timeouts would be ours.
func JudgeSites(siteRules, sitesRules []Rule, res *probe.SitesResult) (Verdict, map[string]Verdict) {
	verdicts := map[string]Verdict{}
	var failed, cutHosts []string
	zone := map[string][2]int{} // zone -> checked, answered
	checked, okN, answered := 0, 0, 0
	fakeOK, pathBroken, clock, noInternet, dnsDown := false, false, false, false, false
	for _, s := range res.Sites {
		if s.Check == nil {
			continue
		}
		f := s.Check.Facts()
		v := Match(siteRules, f)
		verdicts[s.Host] = v
		checked++
		isOK := slices.Contains(siteOK, v.ID)
		// Opened as usual, or the site itself replied though not fine (4xx, 5xx, 429, geo).
		reply := isOK || f["tls.status"] == "ok" && f["dns.system"] == "ok" && f["http.class"] != "" && f["http.class"] != "fail"
		z := zone[s.Zone]
		z[0]++
		if reply {
			answered++
			z[1]++
		}
		zone[s.Zone] = z
		if isOK {
			okN++
			fakeOK = fakeOK || f["dns.match"] == "fakeip"
		} else {
			failed = append(failed, s.Host)
		}
		if slices.Contains(siteCut, v.ID) || v.ID == "dpi_not_listed" && (f["tls.control"] == "ok" || f["http.status"] == "reset") {
			cutHosts = append(cutHosts, s.Host)
		}
		pathBroken = pathBroken || v.ID == "proxy_path_broken"
		clock = clock || v.ID == "clock_wrong"
		noInternet = noInternet || v.ID == "no_internet"
		dnsDown = dnsDown || v.ID == "isp_dns_down"
	}

	facts := map[string]string{
		"sites.total": strconv.Itoa(len(res.Sites)), "sites.checked": strconv.Itoa(checked),
		"sites.ok": strconv.Itoa(okN), "sites.answered": strconv.Itoa(answered), "sites.failed": strconv.Itoa(checked - okN),
	}
	if len(failed) > 0 {
		facts["sites.failed_hosts"] = strings.Join(failed, ", ")
	}
	status := "warn"
	if checked > 0 {
		switch {
		case okN == checked:
			facts["sites.state"] = "all"
			if checked == len(res.Sites) {
				status = "ok"
			}
		case answered > 0:
			facts["sites.state"] = "some"
		default:
			facts["sites.state"] = "none"
			status = "fail"
		}
	}
	for name, z := range zone {
		facts["sites."+name] = "some"
		switch z[1] {
		case z[0]:
			facts["sites."+name] = "all"
		case 0:
			facts["sites."+name] = "none"
		}
	}
	if len(cutHosts) > 0 {
		facts["sites.cut"], facts["sites.cut_n"], facts["sites.cut_hosts"] = "true", strconv.Itoa(len(cutHosts)), strings.Join(cutHosts, ", ")
	}
	if pathBroken && !fakeOK {
		facts["sites.vpn_path"] = "broken"
	}
	for k, on := range map[string]bool{"clock": clock, "no_internet": noInternet, "dns_down": dnsDown, "incomplete": checked < len(res.Sites)} {
		if on {
			facts["sites."+k] = "true"
		}
	}
	res.Steps = append(res.Steps, probe.Step{ID: "sites", Status: status, Facts: facts})
	return Match(sitesRules, res.Facts()), verdicts
}
