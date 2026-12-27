package report

import (
	"cmp"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

// LiveFileName is a file name for the report on a stability check.
func LiveFileName(res *live.Result, hide bool) string {
	target := "chain"
	if res.Server != nil {
		target = res.Server.IP.String()
		if res.Server.Name != "" {
			target = res.Server.Name
		}
		target = fileTarget(target, res.Mask, hide)
	}
	return fmt.Sprintf("whynet-stability-%s-%s.md", target, res.Started.Format("2006-01-02-150405"))
}

// LinkName is how the window and the report call a link.
func LinkName(t *locales.Texts, l live.Link) string {
	switch {
	case l.ID == live.Router && l.Kind == "wifi":
		return t.Live["link_router_wifi"]
	case l.ID == live.Router && l.Kind == "cable":
		return t.Live["link_router_cable"]
	case l.ID == live.Beyond && l.Kind == "vpn":
		return t.Live["link_beyond_vpn"]
	}
	return t.Live["link_"+l.ID]
}

// HopNote explains a node of the route in words.
func HopNote(t *locales.Texts, h live.Hop, standIn netip.Addr) string {
	var notes []string
	if standIn.IsValid() && h.Addr == standIn.String() {
		notes = append(notes, t.Live["note_stand_in"])
	}
	if h.Note != "" {
		notes = append(notes, t.Live["note_"+h.Note])
	}
	if h.LossCounts {
		notes = append(notes, t.Live["note_loss"])
	}
	if h.Jump {
		notes = append(notes, t.Live["note_jump"])
	}
	return strings.Join(notes, "; ")
}

// LiveDiagnosis preserves the rule's verdict. A stable session may still contain brief episodes.
func LiveDiagnosis(t *locales.Texts, res *live.Result, id string) locales.Diagnosis {
	d := t.LiveDiagnoses[id]
	if id == "live_stable" && (res.Total > 0 || len(res.Spikes) > 0) {
		d.Title, d.Explain = t.Live["brief_title"], t.Live["brief_delay"]
		if res.Facts["live.episode_loss"] == "true" || slices.ContainsFunc(res.Spikes, func(e live.Episode) bool { return e.Lost > 0 }) {
			d.Explain = t.Live["brief_loss"]
		}
	}
	return d
}

// LiveExtras are the verdict's extra lines: the Wi-Fi signal, the rhythm of the spikes, the CPU,
// the game's frames, the lag marks. verdict is the verdict's id.
func LiveExtras(t *locales.Texts, res *live.Result, verdict string) []string {
	var out []string
	L := t.Live
	if res.WiFi != nil && res.Facts["live.router"] == "unstable" {
		out = append(out, locales.Fill(L["wifi_line"], map[string]string{"signal": strconv.Itoa(res.WiFi.AvgSignal), "band": t.Decimal(cmp.Or(res.WiFi.Last.Band, "?"))}))
	}
	if s := res.Facts["live.router_periodic_s"]; s != "" && res.Facts["live.router_kind"] == "wifi" {
		out = append(out, locales.Fill(L["periodic"], map[string]string{"s": s}))
	}
	if res.CPU != nil && res.CPU.Max >= live.CPUBusy {
		out = append(out, locales.Fill(L["cpu_line"], map[string]string{"avg": strconv.Itoa(res.CPU.Avg), "max": strconv.Itoa(res.CPU.Max),
			"busy": t.Decimal(fmtPct1(res.CPU.BusyPct))}))
	}
	if f := res.Frames; f != nil {
		vars := FramesVars(f)
		switch {
		case verdict == "live_pc_cpu" || verdict == "live_pc_frames": // the verdict itself says it
		case res.Facts["live.frames_stalled"] == "true":
			out = append(out, locales.Fill(L["frames_also"], vars))
		case f.StallsTotal > 0:
			out = append(out, locales.Fill(L["frames_few"], vars))
		default:
			out = append(out, locales.Fill(L["frames_ok"], vars))
		}
		if f.EndS > 0 { // whatever the verdict: what came after the break is unknown
			out = append(out, locales.Fill(L["frames_cut"], map[string]string{"at": fmt.Sprintf("%d:%02d", int(f.EndS)/60, int(f.EndS)%60)}))
		}
	} else if s := res.Facts["live.frames"]; s == "no_game" || s == "declined" || s == "failed" {
		out = append(out, L["frames_"+s])
	}
	names := map[string]string{}
	for _, l := range res.Links {
		names[l.ID] = LinkName(t, l.Link)
	}
	for _, m := range res.Lags {
		out = append(out, LagText(t, m, names, false))
	}
	return out
}

// AgoS is positive for an event before the mark and negative for an early keypress.
func lagDirection(ago float64) string {
	if ago > 0 {
		return "before"
	}
	if ago < 0 {
		return "after"
	}
	return "at"
}

func lagMissedReply(m live.LagMark) bool {
	// A reply from a different link cannot stand in for the one that timed out.
	return m.Lost || (!m.HasReply && m.WorstMs == 0)
}

// LagText describes the network event nearest a "лагнуло" mark, if any.
// The chart uses the short form. No conclusion is drawn from a mark.
func LagText(t *locales.Texts, m live.LagMark, names map[string]string, short bool) string {
	vars := map[string]string{"time": m.At.Format("15:04:05"), "link": names[m.Link], "worst": live.FmtMs(m.WorstMs)}
	prefix := "lag_"
	if short {
		prefix = "lag_short_"
	}
	key := "calm"
	if m.Spike {
		key = "network"
		if lagMissedReply(m) {
			key = "loss"
		}
		vars["when"] = locales.Fill(t.Live["lag_"+lagDirection(m.AgoS)], map[string]string{
			"s": t.Decimal(strconv.FormatFloat(math.Abs(m.AgoS), 'f', -1, 64)),
		})
	}
	s := locales.Fill(t.Live[prefix+key], vars)
	if m.Stall {
		s += locales.Fill(t.Live[prefix+"stall"], map[string]string{"ms": strconv.Itoa(int(m.StallMs)),
			"ago": t.Decimal(strconv.FormatFloat(max(m.StallAgoS, 0), 'f', -1, 64))})
	}
	if m.CPU >= 0 {
		s += locales.Fill(t.Live[prefix+"cpu"], map[string]string{"cpu": strconv.Itoa(m.CPU)})
	}
	return s
}

// FramesVars are the game's numbers as the texts use them.
func FramesVars(f *live.FramesSummary) map[string]string {
	return map[string]string{"exe": f.Exe, "fps": strconv.Itoa(int(f.FPSMedian + 0.5)), "low": strconv.Itoa(int(f.FPSLow1 + 0.5)),
		"worst": live.FmtMs(f.WorstMs), "n": strconv.Itoa(f.StallsTotal)}
}

func cpuCell(v int) string {
	if v < 0 {
		return "—"
	}
	return strconv.Itoa(v) + " %"
}

func fmtPct1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// LiveMarkdown renders the AI report of a stability check; prev (may be nil) is the check it is
// compared with. With hide, the private values in res.Mask are replaced across the whole text.
func LiveMarkdown(res *live.Result, v rules.Verdict, t *locales.Texts, hide bool, prev *live.Result) string {
	if hide {
		copy := *res
		if res.WiFi != nil {
			wifi := *res.WiFi
			wifi.Last.SSID = "[wifi-name]"
			copy.WiFi = &wifi
		}
		copy.Input = maskSiteURL(strings.TrimSpace(res.Input), true)
		res = &copy
	}
	L, r := t.Live, t.Report
	d := LiveDiagnosis(t, res, v.ID)
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	w("# %s\n\n", L["report_title"])
	w("> **%s** %s\n\n", r["ai_label"], L["report_prompt"])

	w("## %s\n\n", r["summary"])
	if res.Server != nil {
		via := ""
		if res.Server.Via == "doh" {
			via = " — " + L["doh"]
		}
		w("- %s: %s (`%s`)%s\n", L["target"], strings.TrimSpace(res.Input), res.Server.IP, via)
	} else {
		w("- %s: %s\n", L["target"], L["target_none"])
	}
	w("- %s: %s\n", r["time"], res.Started.Format("2006-01-02 15:04:05 -07:00"))
	w("- %s: %d %s %02d %s\n", L["duration"], res.Seconds/60, L["min_unit"], res.Seconds%60, t.UI["sec"])
	w("- %s: **%s** (%s). %s\n", r["verdict"], d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, res.Facts))
	w("- %s: %s\n", t.UI["rules_name"], ruleLabel(t, v.Revision))
	for _, x := range LiveExtras(t, res, v.ID) {
		w("  %s\n", x)
	}
	w("- %s: %s\n", r["advice"], locales.Fill(d.Advice, res.Facts))
	if osv, _ := res.Local["os"].(string); osv != "" {
		w("- %s: %s\n", r["computer"], osv)
	}
	if pub, _ := res.Local["public"].(map[string]string); pub["isp"] != "" {
		w("- %s: %s (%s, %s)\n", r["isp"], pub["isp"], pub["asn"], pub["country"])
	}
	privacy := r["privacy_shown"]
	if hide {
		privacy = r["privacy_hidden"] + "; " + L["wifi_ssid_hidden"]
	}
	w("- %s: %s\n", r["privacy"], privacy)

	writeLinks(w, t, res)
	if len(res.Trace) > 0 {
		var standIn netip.Addr
		for _, l := range res.Links {
			if l.ID == live.Target {
				standIn = l.StandIn
			}
		}
		w("\n## %s\n\n| %s | %s | %s | %s | %s | %s |\n|---|---|---|---|---|---|\n", L["report_trace"],
			L["col_ttl"], L["col_node"], L["col_network"], L["col_loss"], L["col_trace_ms"], L["col_note"])
		for _, h := range res.Trace {
			network := strings.TrimSpace(h.Network + " " + paren(h.ASN))
			if h.TTL == 1 && h.Addr != "*" && network == "" {
				network = L["home_network"]
			}
			ms := "—"
			if h.Addr != "*" {
				ms = live.FmtMs(h.Median) + " / " + live.FmtMs(h.Worst)
			}
			w("| %d | %s | %s | %d / %d | %s | %s |\n", h.TTL, h.Addr, cell(network), h.Lost, h.Sent, ms, cell(HopNote(t, h, standIn)))
		}
	}
	if res.WiFi != nil {
		x := res.WiFi.Last
		w("\n## %s\n\n- %s: %d %% (min %d %%, %d readings), RSSI %d dBm\n- %s: %s GHz, %s %d\n- %s: %s, %d / %d Mbit/s\n- SSID: %s\n",
			L["report_wifi"], L["wifi_signal"], res.WiFi.AvgSignal, res.WiFi.MinSignal, res.WiFi.Readings, x.RSSI,
			L["wifi_band"], cmp.Or(x.Band, "?"), L["wifi_channel"], x.Channel, L["wifi_phy"], cmp.Or(x.PHY, "?"), x.RxMbps, x.TxMbps, x.SSID)
	}
	if res.CPU != nil {
		w("\n## %s\n\n- average %d %%, max %d %%, at %d %% or more: %s %% of the time (%d readings, every 0.5 s, whole computer)\n",
			L["report_cpu"], res.CPU.Avg, res.CPU.Max, live.CPUBusy, fmtPct1(res.CPU.BusyPct), res.CPU.Readings)
	}
	writeFrames(w, t, res)
	if len(res.Lags) > 0 {
		w("\n## %s\n\n", L["report_lags"])
		for _, m := range res.Lags {
			worst := "—"
			if m.Spike && (m.HasReply || m.WorstMs > 0) {
				worst = live.FmtMs(m.WorstMs) + " ms"
				if m.Lost {
					worst = locales.Fill(L["lag_elsewhere"], map[string]string{"ms": live.FmtMs(m.WorstMs)})
				}
			}
			event := "none"
			if m.Spike {
				event = "spike"
				if lagMissedReply(m) {
					event = "missed reply"
				}
				if m.AgoS != 0 {
					event += fmt.Sprintf(" %v s", math.Abs(m.AgoS))
				}
				event += " " + lagDirection(m.AgoS) + " mark"
			}
			w("- %s: network event: %s; link: %s; worst: %s; CPU max: %s",
				m.At.Format("15:04:05"), event, cmp.Or(m.Link, "-"), worst, cpuCell(m.CPU))
			if res.Frames != nil {
				w("; game frame stall: %v", m.Stall)
				if m.Stall {
					w(" (%v s before, %s ms)", m.StallAgoS, live.FmtMs(m.StallMs))
				}
			}
			w("\n")
		}
	}
	if len(res.Spikes) > 0 {
		w("\n## %s\n\n| time | link | seconds | worst ms | lost |\n|---|---|---|---|---|\n", L["report_spikes"])
		for _, e := range res.Spikes {
			worst := "—"
			if e.HasReply || e.WorstMs > 0 {
				worst = live.FmtMs(e.WorstMs)
			}
			w("| %s | %s | %.1f | %s | %d |\n", e.At.Format("15:04:05"), e.Link, e.Seconds, worst, e.Lost)
		}
		if more := res.Total - len(res.Spikes); more > 0 {
			w("\n%s\n", locales.Fill(L["report_spikes_more"], map[string]string{"n": strconv.Itoa(more)}))
		}
	}
	if len(res.Buckets) > 0 {
		w("\n## %s\n\nEach cell: best / median / worst ms · lost.\n\n| time |", L["report_buckets"])
		for _, l := range res.Links {
			w(" %s |", l.ID)
		}
		cols := len(res.Links)
		if res.CPU != nil {
			w(" CPU max |")
			cols++
		}
		if res.Frames != nil {
			w(" game min fps | stalls |")
			cols += 2
		}
		w("\n|---|%s\n", strings.Repeat("---|", cols))
		for _, bk := range res.Buckets {
			w("| %s |", bk.At.Format("15:04:05"))
			for _, l := range res.Links {
				switch s, ok := bk.Links[l.ID]; {
				case !ok:
					w(" — |")
				case s.NoReplies:
					w(" — · %d |", s.Lost)
				default:
					w(" %s / %s / %s · %d |", live.FmtMs(s.Min), live.FmtMs(s.Median), live.FmtMs(s.Max), s.Lost)
				}
			}
			if res.CPU != nil {
				w(" %s |", cpuCell(bk.CPU))
			}
			if res.Frames != nil {
				fps := "—" // the game was not in front
				if bk.FPSMin >= 0 {
					fps = strconv.Itoa(int(bk.FPSMin + 0.5))
				}
				w(" %s | %d |", fps, bk.Stalls)
			}
			w("\n")
		}
	}
	if prev != nil {
		w("\n## %s\n\n- %s: %s, %d s\n", L["report_compare"], r["time"], prev.Started.Format("15:04:05"), prev.Seconds)
		writeLinks(w, t, prev)
	}
	if len(res.Errors) > 0 {
		w("\n## %s\n\n", L["report_errors"])
		for k, e := range res.Errors {
			w("- %s: %s\n", k, cell(e))
		}
	}

	writeEvidence(&b, t, res.Combined, res.Traffic, nil)
	return finishReport(b.String(), r, map[string]any{"verdict": v, "check": res}, hide, res.Mask)
}

// writeFrames is the game's frames section; a line on why there is none when they were asked for.
func writeFrames(w func(string, ...any), t *locales.Texts, res *live.Result) {
	f := res.Frames
	if f == nil {
		if s := res.Facts["live.frames"]; s == "no_game" || s == "declined" || s == "failed" {
			w("\n## %s\n\n- not recorded: %s (%s)\n", t.Live["report_frames"], s, t.Live["frames_"+s])
		}
		return
	}
	w("\n## %s\n\n", t.Live["report_frames"])
	w("- game: %s (its window in front %s %% of the recording; picked as the program with the most frames while in front)\n", f.Exe, fmtPct1(f.FrontPct))
	if f.EndS > 0 {
		w("- the frame recording broke off at %s s: nothing after it is known about the game (the chart shows it as not in front), and the share above counts only the time before\n", strconv.FormatFloat(f.EndS, 'f', 1, 64))
	}
	w("- frames counted: %d; fps median %s, average %s, 1 %% low %s; worst frame %s ms\n", f.Frames,
		fmtPct1(f.FPSMedian), fmtPct1(f.FPSAvg), fmtPct1(f.FPSLow1), live.FmtMs(f.WorstMs))
	w("- stalls (a frame over max(3 × the median frame of the 2 s before, 100 ms); within 1 s = one): %d; at a moment the network jumped: %d; at CPU ≥ %d %%: %d\n",
		f.StallsTotal, f.StallsNet, live.CPUBusy, f.StallsCPU)
	if len(f.Stalls) > 0 {
		w("\n| time | longest frame, ms | CPU max | network jumped |\n|---|---|---|---|\n")
		for _, s := range f.Stalls {
			w("| %s | %s | %s | %v |\n", s.At.Format("15:04:05.0"), live.FmtMs(s.Ms), cpuCell(s.CPU), s.Net)
		}
		if more := f.StallsTotal - len(f.Stalls); more > 0 {
			w("\n%d more not listed\n", more)
		}
	}
	if len(f.Pauses) > 0 {
		w("\nPauses over 2 s (loading, menus; not stalls):")
		for _, p := range f.Pauses {
			w(" %s (%s s);", p.At.Format("15:04:05"), strconv.FormatFloat(p.Ms/1000, 'f', 1, 64))
		}
		w("\n")
	}
}

func writeLinks(w func(string, ...any), t *locales.Texts, res *live.Result) {
	L := t.Live
	w("\n## %s\n\n| %s | %s | state | %s | %s | %s | %s | %s |\n|---|---|---|---|---|---|---|---|\n", L["report_links"],
		L["col_link"], L["col_addr"], L["col_usual"], L["col_p95"], L["col_worst"], L["col_loss"], L["col_own"])
	for _, l := range res.Links {
		addr := l.Addr.String()
		if l.StandIn.IsValid() {
			addr += " → " + l.StandIn.String()
		}
		switch l.State {
		case "unmeasured":
			w("| %s | %s | %s | — | — | — | — | — |\n", LinkName(t, l.Link), addr, L["unmeasured"])
			continue
		case "silent":
			w("| %s | %s | silent | — | — | — | %.1f %% | — |\n", LinkName(t, l.Link), addr, l.LossPct)
			continue
		}
		w("| %s | %s | %s | %s ms | %s ms | %s ms | %.1f %% | %d (%.1f %%) |\n", LinkName(t, l.Link), addr, l.State,
			live.FmtMs(l.Median), live.FmtMs(l.P95), live.FmtMs(l.Worst), l.LossPct, l.Own, l.OwnPct)
	}
}

func paren(s string) string {
	if s == "" {
		return ""
	}
	return "(" + s + ")"
}
