package report

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"whynet/internal/health"
	"whynet/internal/inspect"
	"whynet/locales"
	"whynet/rules"
)

// NetworkArea is a short Windows result and the evidence behind it.
// The same tables feed the window, CLI and saved report.
type NetworkArea struct {
	ID      string      `json:"id"`
	Title   string      `json:"title"`
	Status  string      `json:"status"`
	Summary string      `json:"summary"`
	Tables  []*AppTable `json:"tables"`
}

// local must be false for a saved report, including unmasked reports.
func HealthNetwork(res *health.Result, finds []rules.Rule, t *locales.Texts, local bool) []NetworkArea {
	var out []NetworkArea
	facts := res.Facts()
	for _, s := range res.Steps {
		if !slices.Contains(health.NetworkAreas, s.ID) {
			continue
		}
		st := t.Steps[s.ID]
		v := &AppTable{Title: st.Name, Note: st.What}
		a := NetworkArea{ID: s.ID, Title: st.Name, Status: AreaStatus(s, finds), Tables: []*AppTable{v}}
		switch s.ID {
		case "health_loss", "health_ping":
			if d, _ := res.Evidence("health_loss", "echo").(*health.EchoSeries); d != nil && s.Status != "error" && s.Status != "skip" {
				if s.ID == "health_loss" {
					a.Summary = echoLoss(t, d, v)
				} else {
					a.Summary = a.ping(t, d, v)
				}
				if d.VPN {
					v.Note += " " + t.Health["n_vpn"]
				}
			}
		case "health_dns_series":
			if d, _ := s.Evidence["resolvers"].([]health.DNSRun); len(d) > 0 {
				a.Summary = dnsResults(t, d, v, local)
			}
		case "health_traffic":
			if d, _ := s.Evidence["traffic"].(*health.LinkActivity); d != nil {
				a.Summary = activityResults(t, d, v)
				if d.Apps != nil {
					v.Note += " " + t.Health["n_app_note"]
					a.Tables = append(a.Tables, trafficTables(t, d.Apps, local)...)
				}
			}
		case "health_events":
			if d, _ := s.Evidence["journal"].(*inspect.Journal); d != nil {
				j := ToolTable(&inspect.Result{Kind: "journal", Started: res.Started, Journal: d}, rules.Verdict{}, t)
				v.Summary, v.Columns, v.Rows, v.Note = j.Summary, j.Columns, j.Rows, j.Note
				f := s.Facts
				v.Summary = append(v.Summary, locales.Fill(t.Health["n_journal_detail"], map[string]string{
					"dns": f["health.journal_dns"], "dhcp": f["health.journal_dhcp"], "reset": f["health.journal_adapter"], "off": f["health.journal_disconnects"], "wake": f["health.journal_after_wake"],
				}))
				a.Summary = locales.Fill(t.Health["n_journal"], map[string]string{"n": strconv.Itoa(len(d.Entries)), "sources": f["health.journal_sources"] + "/" + strconv.Itoa(len(d.Coverage))})
			}
		case "health_path_mtu":
			if d, _ := s.Evidence["paths"].([]health.PacketPath); len(d) == 2 {
				a.Summary = packetResults(t, d, v)
			}
			if s.Facts["health.df_vpn"] == "true" {
				v.Note += " " + t.Health["n_vpn"]
			}
		case "health_families":
			if d, _ := s.Evidence["comparisons"].(*health.Families); d != nil {
				a.Summary = familyResults(t, d, v)
			}
		case "health_cdn":
			if d, _ := s.Evidence["assets"].([]inspect.CDNSample); len(d) > 0 {
				a.Summary = cdnResults(t, d, v)
			}
		}
		if a.Summary == "" {
			a.Summary = t.Health["n_no_data"]
		}
		switch s.ID {
		case "health_loss", "health_ping", "health_path_mtu", "health_traffic":
			if name := facts["health.mtu_adapter"]; local && name != "" {
				v.Summary = append(v.Summary, locales.Fill(t.Health["n_adapter_source"], map[string]string{"adapter": name}))
			}
			if facts["health.adapter_fallback"] == "true" {
				v.Note += " " + t.Health["n_adapter_fallback"]
			}
		}
		v.Summary = append([]string{a.Summary}, v.Summary...)
		if issue := HealthAreaIssue(t, s); issue != "" {
			v.Summary = append(v.Summary, issue)
		}
		out = append(out, a)
	}
	return out
}

func ratio(n, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%d/%d", n, total)
}

func netState(t *locales.Texts, key string) string {
	if label := t.Health["n_"+key]; label != "" {
		return label
	}
	return t.Health["n_unknown"]
}

func echoLoss(t *locales.Texts, d *health.EchoSeries, v *AppTable) string {
	h := t.Health
	v.Columns = []string{h["n_target"], h["n_replies"], h["n_missed"], h["n_unknown"]}
	v.Note = h["n_loss_note"]
	for _, p := range d.Peers {
		missed := "—"
		if p.Replies > 0 {
			missed = fmt.Sprintf("%d · %s%%", p.Missed, t.Decimal(fmt.Sprintf("%.1f", float64(p.Missed)*100/float64(p.Sent))))
		} else if p.Sent > 0 {
			missed = h["n_silent"]
		}
		v.Rows = append(v.Rows, []string{t.Tools[p.ID], ratio(p.Replies, p.Sent), missed, strconv.Itoa(p.Unknown)})
	}
	misses := func(p health.EchoPeer) string {
		if p.Sent > 0 && p.Replies == 0 {
			return h["n_silent"]
		}
		return ratio(p.Missed, p.Sent)
	}
	g, x, y := d.Peers[0], d.Peers[1], d.Peers[2]
	if d.SubMS {
		if g.Sent == 0 {
			return ""
		}
		return locales.Fill(h["n_loss_gateway"], map[string]string{"router": misses(g)})
	}
	v.Summary = append(v.Summary, locales.Fill(h["n_pair"], map[string]string{"n": strconv.Itoa(d.PairedMisses)}))
	ext := misses(x) + " · " + misses(y)
	if x.Replies > 0 && y.Replies > 0 {
		ext = ratio(x.Missed+y.Missed, x.Sent+y.Sent)
	}
	if g.Sent+x.Sent+y.Sent == 0 {
		return ""
	}
	return locales.Fill(h["n_loss"], map[string]string{"router": misses(g), "other": ext})
}

func (a *NetworkArea) ping(t *locales.Texts, d *health.EchoSeries, v *AppTable) string {
	h := t.Health
	v.Columns = []string{h["n_target"], h["n_typical"], h["n_worst"], h["n_spikes"]}
	rounds := &AppTable{Title: h["n_rounds"], Note: h["n_rounds_note"], Columns: []string{t.Tools["at"]}}
	delay := func(us int64) string {
		if us < 1000 {
			return "<1 " + t.Report["ms"]
		}
		return t.Decimal(fmt.Sprintf("%.1f", float64(us)/1000)) + " " + t.Report["ms"]
	}
	var spikes int
	var worst int64
	valid := false
	for _, p := range d.Peers {
		name := t.Tools[p.ID]
		rounds.Columns = append(rounds.Columns, name)
		m, w, n := "—", "—", "—"
		if p.Replies >= 5 {
			m, w, n = delay(p.Median), delay(p.Worst), strconv.Itoa(p.Spikes)
			if d.Usable(p) {
				worst = max(worst, p.Worst)
				spikes += p.Spikes
				valid = true
			}
		}
		v.Rows = append(v.Rows, []string{name, m, w, n})
	}
	for i, at := range d.Times {
		row := []string{at.Format("15:04:05.0")}
		for _, p := range d.Peers {
			val := "—"
			if i < len(p.Points) {
				point := p.Points[i]
				val = netState(t, point.State)
				if point.State == "ok" {
					val = delay(point.US)
				}
				if point.Spike {
					val += " ↑"
				}
			}
			row = append(row, val)
		}
		rounds.Rows = append(rounds.Rows, row)
	}
	if len(rounds.Rows) > 0 {
		a.Tables = append(a.Tables, rounds)
	}
	if !valid {
		return ""
	}
	summary := locales.Fill(h["n_ping"], map[string]string{"n": strconv.Itoa(spikes), "max": delay(worst)})
	if d.SubMS {
		return t.Tools["gateway"] + " · " + summary
	}
	v.Summary = append(v.Summary, locales.Fill(h["n_pair_spikes"], map[string]string{"n": strconv.Itoa(d.PairedSpikes)}))
	return summary
}

func netAttempt(t *locales.Texts, a health.NetAttempt) string {
	if a.State != "ok" {
		return netState(t, a.State)
	}
	return strconv.FormatInt(a.MS, 10) + " " + t.Report["ms"]
}

func dnsResults(t *locales.Texts, d []health.DNSRun, v *AppTable, local bool) string {
	h := t.Health
	v.Columns = []string{h["n_resolver"], h["n_replies"], h["n_worst"], h["n_attempts"]}
	v.Note += " " + h["n_dns_note"]
	var ok, all, timeouts int
	for _, r := range d {
		r = r.WithStats()
		server := "#" + strconv.Itoa(r.Index)
		if local && r.Address != "" {
			server += " · " + r.Address
		}
		worst := "—"
		if r.Replies > 0 {
			worst = strconv.FormatInt(r.Worst, 10) + " " + t.Report["ms"]
		}
		var seq []string
		for _, a := range r.Attempts {
			seq = append(seq, netAttempt(t, a))
		}
		if r.Index == 0 {
			continue
		}
		v.Rows = append(v.Rows, []string{server, ratio(r.Replies, len(r.Attempts)), worst, strings.Join(seq, " · ")})
		ok += r.Replies
		all += len(r.Attempts)
		timeouts += r.Timeouts
	}
	if all == 0 {
		return ""
	}
	return locales.Fill(h["n_dns"], map[string]string{"replies": ratio(ok, all), "timeouts": strconv.Itoa(timeouts)})
}

func activityResults(t *locales.Texts, d *health.LinkActivity, v *AppTable) string {
	h, w := t.Health, t.Tools
	v.Columns = []string{w["at"], w["receive"], w["send"], h["n_link"]}
	v.Note = h["n_activity_note"]
	speed := func(n uint64) string {
		if n == 0 {
			return "—"
		}
		return t.Decimal(strconv.FormatFloat(float64(n)/1e6, 'f', -1, 64))
	}
	for _, s := range d.Samples {
		v.Rows = append(v.Rows, []string{s.At.Format("15:04:05.0"), megabits(t, s.Down), megabits(t, s.Up), speed(s.DownLink) + " / " + speed(s.UpLink)})
	}
	if len(v.Rows) == 0 {
		return ""
	}
	return locales.Fill(h["n_peak"], map[string]string{"down": megabits(t, d.PeakDown), "up": megabits(t, d.PeakUp)})
}

func packetResults(t *locales.Texts, d []health.PacketPath, v *AppTable) string {
	h := t.Health
	v.Columns = []string{h["n_packet"], t.Tools["ru"], t.Tools["world"]}
	v.Note += " " + h["n_mtu_note"]
	longer := d[0].Tests
	if len(longer) < len(d[1].Tests) {
		longer = d[1].Tests
	}
	for i, s := range longer {
		row := []string{strconv.Itoa(s.Bytes)}
		for _, p := range d {
			val := "—"
			if i < len(p.Tests) && p.Tests[i].Bytes == s.Bytes {
				val = netState(t, p.Tests[i].State)
			}
			row = append(row, val)
		}
		v.Rows = append(v.Rows, row)
	}
	x, y := d[0].Largest, d[1].Largest
	switch {
	case x+y == 0:
		return ""
	case x == y:
		return locales.Fill(h["n_mtu_both"], map[string]string{"size": strconv.Itoa(x)})
	case x == 0 || y == 0:
		peer := d[0]
		if x == 0 {
			peer = d[1]
		}
		return locales.Fill(h["n_mtu_one"], map[string]string{"size": strconv.Itoa(peer.Largest), "target": t.Tools[peer.ID]})
	}
	return locales.Fill(h["n_mtu"], map[string]string{"a": strconv.Itoa(x), "b": strconv.Itoa(y)})
}

func familyResults(t *locales.Texts, d *health.Families, v *AppTable) string {
	v.Columns = []string{"IPv4", "TCP 443", "IPv6", "TCP 443"}
	v.Note += " " + t.Health["n_ip_note"]
	for _, p := range d.Rows {
		v.Rows = append(v.Rows, []string{p.IPv4, netAttempt(t, p.Four), p.IPv6, netAttempt(t, p.Six)})
	}
	connected := func(has bool, n int) string {
		if !has {
			return t.Health["n_ip_absent"]
		}
		return ratio(n, len(d.Rows))
	}
	return "IPv4 " + connected(d.Has4, d.OK4) + " · IPv6 " + connected(d.Has6, d.OK6)
}

func cdnResults(t *locales.Texts, rows []inspect.CDNSample, v *AppTable) string {
	h, w := t.Health, t.Tools
	v.Columns = []string{"CDN", h["n_kind"], h["n_result"], h["n_duration"]}
	v.Note += " " + h["n_cdn_note"]
	var images, scripts, imageOK, scriptOK int
	for _, a := range rows {
		last := ""
		if len(a.Attempts) == 0 {
			v.Rows = append(v.Rows, []string{a.Host, h["n_"+a.Kind], h["n_unknown"], "—"})
		}
		for i, attempt := range a.Attempts {
			last = attempt.Stage
			status := w["stage_"+last]
			if status == "" {
				status = h["n_unknown"]
			}
			if attempt.Status != 0 {
				status += " · " + strconv.Itoa(attempt.Status)
			}
			if attempt.Timeout {
				status += " · " + h["n_timeout"]
			}
			host := a.Host
			if len(a.Attempts) > 1 {
				host += " · #" + strconv.Itoa(i+1)
			}
			elapsed := "—"
			if attempt.TotalMs > 0 {
				elapsed = strconv.FormatInt(attempt.TotalMs, 10) + " " + t.Report["ms"]
			}
			v.Rows = append(v.Rows, []string{host, h["n_"+a.Kind], status, elapsed})
		}
		if a.Kind == "script" {
			scripts++
			if last == "ok" {
				scriptOK++
			}
		} else {
			images++
			if last == "ok" {
				imageOK++
			}
		}
	}
	return locales.Fill(h["n_cdn"], map[string]string{"steam": ratio(imageOK, images), "scripts": ratio(scriptOK, scripts)})
}
