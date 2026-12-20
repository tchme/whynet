package report

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"whynet/internal/probe"
	"whynet/locales"
)

// AppObservations is shared by the window, console and report. Keep only the
// measurements in the JSON so a language change never needs another recording.
type AppObservations struct {
	Library         bool            `json:"library,omitempty"`
	LibraryReady    bool            `json:"library_ready,omitempty"`
	LibrarySelected bool            `json:"library_selected,omitempty"`
	Download        *AppTable       `json:"download,omitempty"`
	Timeline        *AppTable       `json:"timeline,omitempty"`
	Artwork         []SteamImageRow `json:"artwork,omitempty"`
	Modules         string          `json:"modules"`
	Details         []string        `json:"details"`
	Marks           []AppDelay      `json:"marks"`
	Processes       []ProcessRow    `json:"processes"`
}

type AppDelay struct {
	Time   string `json:"time"`
	Events string `json:"events"`
	Load   string `json:"load"`
}

type ProcessRow struct {
	Name   string `json:"name"`
	CPU    string `json:"cpu"`
	Thread string `json:"thread"`
	Read   string `json:"read"`
	Write  string `json:"write"`
}

func appBytes(t *locales.Texts, b int64) string {
	switch {
	case b < 0:
		return "—"
	case b < 1024:
		return fmt.Sprintf("%d %s", b, t.App["bytes"])
	case b < 1<<20:
		return t.Decimal(fmt.Sprintf("%.1f", float64(b)/1024)) + " " + t.App["kib"]
	default:
		return t.Decimal(fmt.Sprintf("%.1f", float64(b)/(1<<20))) + " " + t.App["mib"]
	}
}

func appPercent(n int) string {
	if n < 0 {
		return "—"
	}
	return strconv.Itoa(n) + "%"
}

func diskLine(t *locales.Texts, rate *probe.DiskRate) string {
	if rate == nil {
		return t.App["disk_unknown"]
	}
	return locales.Fill(t.App["disk_peak"], map[string]string{"read": appBytes(t, rate.Read), "write": appBytes(t, rate.Write)})
}

func windowLine(t *locales.Texts, checks, timeouts int) string {
	if checks == 0 {
		return t.App["window_unknown"]
	}
	if timeouts == 0 {
		return locales.Fill(t.App["window_ok"], map[string]string{"checks": strconv.Itoa(checks)})
	}
	return locales.Fill(t.App["window_counts"], map[string]string{"timeouts": strconv.Itoa(timeouts), "checks": strconv.Itoa(checks)})
}

func appDelay(t *locales.Texts, m probe.AppMark, res *probe.AppResult) AppDelay {
	w, n := t.App, strconv.Itoa
	events := []string{windowLine(t, m.WindowChecks, m.Timeouts)}
	if len(res.Servers) > 0 {
		events = append(events, locales.Fill(w["delay_tcp"], map[string]string{"stuck": n(m.Stuck), "cut": n(m.Cut)}))
	}
	if res.UDP.State == "recorded" && len(res.UDP.Servers) > 0 {
		events = append(events, locales.Fill(w["delay_udp"], map[string]string{"n": n(m.Gaps)}))
	}
	if m.WebErrors > 0 {
		events = append(events, locales.Fill(w["delay_web"], map[string]string{"n": n(m.WebErrors)}))
	}
	load := w["delay_empty"]
	if m.Samples > 0 {
		thread := appPercent(m.Thread)
		if m.ThreadNumber > 0 {
			thread = fmt.Sprintf("#%d · %s", m.ThreadNumber, thread)
		}
		if m.Thread > 0 && m.ThreadProcess > 0 && m.ThreadProcess <= len(res.Activity.Processes) {
			p := res.Activity.Processes[m.ThreadProcess-1]
			thread += fmt.Sprintf(" (%s #%d)", cmp.Or(p.Exe, w["process_helper"]), m.ThreadProcess)
		}
		load = locales.Fill(w["delay_load"], map[string]string{"cpu": appPercent(m.CPU), "thread": thread})
		if m.ReadBytes >= 0 {
			load += " · " + locales.Fill(w["delay_io"], map[string]string{"read": appBytes(t, m.ReadBytes), "write": appBytes(t, m.WriteBytes)})
		}
		if m.Disk != nil {
			load += " · " + diskLine(t, m.Disk)
		}
	}
	return AppDelay{Time: appClock(t, m.AtS), Events: strings.Join(events, " · "), Load: load}
}

func AppActivity(t *locales.Texts, res *probe.AppResult) *AppObservations {
	a := res.Activity
	if a == nil {
		return nil
	}
	v := &AppObservations{Timeline: steamTimeline(t, a), Download: downloadTable(t, a.Download)}
	if a.Library != nil {
		v.Library = true
		v.LibraryReady = a.Library.Status != "failed"
		v.LibrarySelected = a.Library.Selected
	}
	v.Artwork = artworkRows(t, a.Artwork)
	w, n := t.App, strconv.Itoa
	add := func(s string) { v.Details = append(v.Details, s) }
	if a.Background {
		add(w["watch_saved"])
	}
	var peak *probe.DiskRate
	checks, timeouts := 0, 0
	for _, x := range a.Samples {
		if x.Window != "" {
			checks++
		}
		if x.Window == "timeout" {
			timeouts++
		}
		if x.Disk != nil {
			if peak == nil {
				peak = &probe.DiskRate{}
			}
			peak.Read = max(peak.Read, x.Disk.Read)
			peak.Write = max(peak.Write, x.Disk.Write)
		}
	}
	add(windowLine(t, checks, timeouts) + ". " + w["window_note"])
	if a.Partial || len(a.Samples) == 0 {
		add(w["partial"])
	}
	switch {
	case len(a.Modules) > 0:
		v.Modules = locales.Fill(w["modules_found"], map[string]string{"modules": strings.Join(a.Modules, ", ")})
	case a.Scanned == 0:
		add(w["modules_unknown"])
	default:
		add(locales.Fill(w["modules_none"], map[string]string{"n": n(a.Scanned)}))
	}
	if a.Profile != "" {
		total, checked, answered := 0, 0, 0
		for _, s := range res.Servers {
			if !s.Content || s.Ad {
				continue
			}
			total++
			if s.Checked {
				checked++
				if s.Result == "ok" || s.Result == "open" {
					answered++
				}
			}
		}
		if total == 0 {
			add(w["content_missing"])
		} else {
			add(locales.Fill(w["content_checked"], map[string]string{"total": n(total), "checked": n(checked), "answered": n(answered)}))
		}
	}
	if a.Profile == "steam" {
		st := a.Steam
		if st == nil || st.Folders == 0 {
			add(w["steam_unknown"])
		} else {
			ms := strconv.FormatInt(st.WorstMs, 10)
			if st.Icons+st.Heroes == 0 {
				ms = "—"
			} else if st.WorstMs == 0 {
				ms = "<1"
			}
			add(locales.Fill(w["steam_cache"], map[string]string{"folders": n(st.Folders), "icons": n(st.Icons), "heroes": n(st.Heroes), "before": n(st.Before), "ms": ms}) + " " + w["steam_scope"])
		}
		if st == nil || st.Logs == 0 {
			add(w["steam_no_logs"])
		} else {
			counts := map[string]string{"network": "—", "tls": "—", "details": "—"}
			if st.JSLog || st.Logs == 2 {
				counts["network"], counts["details"] = n(len(st.NetworkAtS)), n(len(st.DetailsAtS))
			}
			if st.CEFLog || st.Logs == 2 {
				counts["tls"] = n(len(st.TLSAtS))
			}
			add(locales.Fill(w["steam_logs"], counts))
			if st.LogGap || st.Logs < 2 {
				add(w["steam_gap"])
			}
		}
	}
	add(diskLine(t, peak))
	for _, m := range a.Marks {
		v.Marks = append(v.Marks, appDelay(t, m, res))
	}
	for _, p := range a.Processes {
		name := fmt.Sprintf("%s #%d", cmp.Or(p.Exe, w["process_helper"]), p.Number)
		v.Processes = append(v.Processes, ProcessRow{Name: name, CPU: appPercent(p.PeakCPU), Thread: appPercent(p.PeakThread), Read: appBytes(t, p.ReadBytes), Write: appBytes(t, p.WriteBytes)})
	}
	return v
}

func writeActivity(w func(string, ...any), t *locales.Texts, res *probe.AppResult) {
	v := AppActivity(t, res)
	if v == nil {
		return
	}
	a := t.App
	w("\n## %s\n\n", a["activity_title"])
	if v.Modules != "" {
		w("- %s\n", v.Modules)
	}
	for _, line := range v.Details {
		w("- %s\n", line)
	}
	writeAppTable(w, v.Timeline)
	writeAppTable(w, v.Download)
	if len(v.Artwork) > 0 {
		w("\n### %s\n\n%s\n\n", a["game_title"], a["game_note"])
		for _, im := range v.Artwork {
			w("- **%s** · %s. %s %s\n", im.Label, im.Local, im.Timing, im.Online)
		}
	}
	if len(v.Marks) > 0 {
		w("\n### %s\n\n%s\n\n", a["delay_title"], a["delay_range"])
		for _, m := range v.Marks {
			w("- **%s** · %s. %s\n", m.Time, m.Events, m.Load)
		}
	}
	if len(v.Processes) > 0 {
		w("\n### %s\n\n%s\n\n%s\n|---|---|---|---|---|\n", a["process_title"], a["process_note"], a["process_cols"])
		for _, p := range v.Processes {
			w("| %s | %s | %s | %s | %s |\n", cell(p.Name), p.CPU, p.Thread, p.Read, p.Write)
		}
	}
}
