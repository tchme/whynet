package probe

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AppRecording keeps all clocks relative to the same start, after any UAC prompt.
type AppRecording struct {
	Capture  string
	Started  time.Time
	Duration time.Duration
	Servers  []*AppServer
	Activity *AppActivity
}

const maxAppEvents = 120

// A long wait may start well before the user notices it and marks a delay.
type AppInterval struct {
	FromS float64 `json:"from_s"`
	ToS   float64 `json:"to_s"`
}

// AppMarks belongs to one recording. The shortcut and button share one clock and one count.
type AppMarks struct {
	mu      sync.Mutex
	start   time.Time
	watch   bool
	trigger time.Time
	times   []float64
	closed  bool
}

func NewAppMarks() *AppMarks { return &AppMarks{start: time.Now()} }

// NewWatchMarks freezes the beginning of a rolling capture at the first mark.
func NewWatchMarks() *AppMarks { return &AppMarks{start: time.Now(), watch: true} }

func (m *AppMarks) Mark() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0
	}
	now := time.Now()
	if m.watch {
		if !m.trigger.IsZero() {
			return 0
		}
		m.trigger = now
	}
	at := sec(now.Sub(m.start))
	if len(m.times) >= maxAppEvents || len(m.times) != 0 && at-m.times[len(m.times)-1] < 0.5 {
		return 0
	}
	m.times = append(m.times, at)
	return len(m.times)
}

func (m *AppMarks) finish() []AppMark {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	var out []AppMark
	for _, at := range m.times {
		out = append(out, AppMark{AtS: at})
	}
	return out
}

func appProfile(exe string) string {
	exe = strings.ToLower(exe)
	if parent := launcherParent[exe]; parent != "" {
		exe = parent
	}
	switch exe {
	case "spotify.exe":
		return "spotify"
	case "steam.exe":
		return "steam"
	case "discord.exe", "discordptb.exe", "discordcanary.exe":
		return "discord"
	case "epicgameslauncher.exe":
		return "epic"
	case "battle.net.exe":
		return "battle"
	case "eadesktop.exe":
		return "ea"
	case "upc.exe":
		return "ubisoft"
	}
	return ""
}

// Tag names on recorded connections separately from independent sample requests.
var appContentNames = map[string][]string{
	"spotify": spotifyHosts,
	"steam":   {"steamstatic.com", "steamusercontent.com", "steamcontent.com", "steamcdn-a.akamaihd.net"},
	"discord": {"cdn.discordapp.com", "media.discordapp.net", "images-ext-1.discordapp.net", "images-ext-2.discordapp.net"},
	"epic":    {"epicgames-download1.akamaized.net", "download.epicgames.com", "cdn1.epicgames.com", "cdn2.epicgames.com"},
	"battle":  {"cdn.blizzard.com", "blz-contentstack-images.akamaized.net"},
	"ea":      {"akamai.cdn.ea.com", "eaassets-a.akamaihd.net"},
	"ubisoft": {"ubistatic-a.akamaihd.net", "ubisoftconnect.com.cdn.cloudflare.net"},
}

func contentHost(profile, name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for _, suffix := range appContentNames[profile] {
		if name == suffix || strings.HasSuffix(name, "."+suffix) {
			return true
		}
	}
	return false
}

// AppActivity contains only selected counters, known product labels and relative times.
// Process numbers are local to the recording. No paths, window titles, log lines or game IDs.
type AppActivity struct {
	LibraryTCP []float64       `json:"library_tcp_at_s,omitempty"`
	Library    *LibrarySummary `json:"library,omitempty"`
	Download   *DownloadResult `json:"download,omitempty"`
	Timeline   *SteamTimeline  `json:"timeline,omitempty"`
	Artwork    *SteamArtwork   `json:"artwork,omitempty"`
	Background bool            `json:"background,omitempty"`
	Profile    string          `json:"profile,omitempty"`
	Samples    []AppSample     `json:"samples,omitempty"`
	Processes  []AppProcess    `json:"processes,omitempty"`
	Scanned    int             `json:"modules_scanned"`
	Modules    []string        `json:"modules,omitempty"`
	Steam      *SteamActivity  `json:"steam,omitempty"`
	Marks      []AppMark       `json:"marks,omitempty"`
	Partial    bool            `json:"partial,omitempty"`
}

// CPU percentages use one logical processor as 100%. -1 means no comparable readings.
type AppProcess struct {
	Number     int    `json:"number"`
	Exe        string `json:"exe,omitempty"` // selected or known helper only
	PeakCPU    int    `json:"peak_cpu_pct"`
	PeakThread int    `json:"peak_thread_pct"`
	ReadBytes  int64  `json:"read_bytes"`
	WriteBytes int64  `json:"write_bytes"`
}

type AppSample struct {
	AtS           float64   `json:"at_s"`
	CPU           int       `json:"cpu_pct"`
	Thread        int       `json:"thread_pct"`
	ThreadProcess int       `json:"thread_process,omitempty"`
	ThreadNumber  int       `json:"thread_number,omitempty"` // local number for a thread that led a sample
	ReadBytes     int64     `json:"read_bytes"`              // process I/O includes pipes and network
	WriteBytes    int64     `json:"write_bytes"`
	Disk          *DiskRate `json:"pc_disk,omitempty"`
	Window        string    `json:"window,omitempty"`           // ok, timeout, or unknown (empty)
	WindowMs      int64     `json:"window_ms,omitempty"`        // successful WM_NULL reply, rounded up
	Repeated      bool      `json:"repeated_timeout,omitempty"` // consecutive timeouts from the same window
}

// DiskRate covers all physical disks and all processes, in bytes per second.
type DiskRate struct {
	Busy  *int  `json:"busy_pct,omitempty"`
	Read  int64 `json:"read_bps"`
	Write int64 `json:"write_bps"`
}

type AppMark struct {
	AtS           float64   `json:"at_s"`
	Samples       int       `json:"samples"`
	CPU           int       `json:"peak_cpu_pct"`
	Thread        int       `json:"peak_thread_pct"`
	ThreadProcess int       `json:"thread_process,omitempty"`
	ThreadNumber  int       `json:"thread_number,omitempty"`
	ReadBytes     int64     `json:"read_bytes"`
	WriteBytes    int64     `json:"write_bytes"`
	Disk          *DiskRate `json:"peak_pc_disk,omitempty"`
	WindowChecks  int       `json:"window_checks"`
	Timeouts      int       `json:"timeouts"`
	Stuck         int       `json:"stuck"`
	Cut           int       `json:"cut"`
	Gaps          int       `json:"udp_gaps"`
	WebErrors     int       `json:"web_errors"`
}

func (m AppMark) near(t float64) bool { return t >= m.AtS-10 && t <= m.AtS+1 }

func (m AppMark) overlaps(events []AppInterval) int {
	n := 0
	for _, event := range events {
		if event.ToS >= m.AtS-10 && event.FromS <= m.AtS+1 {
			n++
		}
	}
	return n
}

func (m AppMark) count(times []float64) int {
	n := 0
	for _, at := range times {
		if m.near(at) {
			n++
		}
	}
	return n
}

func (a *AppActivity) correlate(servers []*AppServer, udp UDPRecording) {
	for i := range a.Marks {
		m := AppMark{AtS: a.Marks[i].AtS, CPU: -1, Thread: -1, ReadBytes: -1, WriteBytes: -1}
		for _, x := range a.Samples {
			if !m.near(x.AtS) {
				continue
			}
			m.Samples++
			m.CPU = max(m.CPU, x.CPU)
			if x.Thread > m.Thread {
				m.Thread, m.ThreadProcess, m.ThreadNumber = x.Thread, x.ThreadProcess, x.ThreadNumber
			}
			if x.ReadBytes >= 0 {
				m.ReadBytes = max(0, m.ReadBytes) + x.ReadBytes
				m.WriteBytes = max(0, m.WriteBytes) + x.WriteBytes
			}
			if x.Disk != nil {
				if m.Disk == nil {
					m.Disk = &DiskRate{}
				}
				m.Disk.Read = max(m.Disk.Read, x.Disk.Read)
				m.Disk.Write = max(m.Disk.Write, x.Disk.Write)
			}
			if x.Window != "" {
				m.WindowChecks++
			}
			if x.Window == "timeout" {
				m.Timeouts++
			}
		}
		for _, s := range servers {
			if !s.Ad {
				m.Stuck += m.overlaps(s.Waits)
				m.Cut += m.count(s.CutAtS)
			}
		}
		if udp.State == "recorded" {
			for _, s := range udp.Servers {
				if s.Steady {
					m.Gaps += m.overlaps(s.gapIntervals)
				}
			}
		}
		if a.Steam != nil {
			m.WebErrors = m.count(a.Steam.NetworkAtS) + m.count(a.Steam.TLSAtS)
		}
		a.Marks[i] = m
	}
}

// A mark, a busy thread, log messages and modules are context, never proof of a hang.
// Restrict repeated timeouts to the marked intervals when the user gave us any.
func activityFacts(s *Step, a *AppActivity, servers []*AppServer, udp UDPRecording) {
	if a == nil {
		s.Status = "skip"
		return
	}
	a.correlate(servers, udp)
	if d := a.Download; d != nil {
		s.Facts["app.download"] = d.State
		s.Facts["app.download_samples"] = strconv.Itoa(len(d.Samples))
		s.Facts["app.download_pauses"] = strconv.Itoa(len(d.Pauses))
		s.Facts["app.download_peak_bps"] = strconv.FormatInt(d.Peak, 10)
		if d.State != "recorded" || d.Partial || len(d.Samples) < 5 || d.Peak < 256<<10 {
			s.Facts["app.download_limited"] = "true"
			s.Status = "warn"
		}
		for _, p := range d.Pauses {
			s.Status = "warn"
			s.Facts["app.download_drop"] = "true"
			if p.Disk >= 2 {
				s.Facts["app.download_disk"] = "true"
			}
			if p.CPU >= 2 {
				s.Facts["app.download_cpu"] = "true"
			}
		}
	}
	if a.Timeline != nil {
		s.Facts["app.timeline"] = "true"
		s.Facts["app.timeline_pairs"] = strconv.Itoa(len(a.Marks) / 2)
		if len(a.Marks) < 2 || len(a.Marks)%2 != 0 || a.Timeline.Partial {
			s.Status = "warn"
		}
		if art := a.Artwork; art != nil && !a.Timeline.Partial && len(a.Timeline.Events) == 2 &&
			art.Icon.Before == "present" && art.Hero.Before == "present" && !art.Icon.Changed && !art.Hero.Changed &&
			art.Icon.State == "ok" && art.Hero.State == "ok" && a.Timeline.Events[0].Kind == "present" && a.Timeline.Events[1].Kind == "present" {
			for i := 1; i < len(a.Marks); i += 2 {
				if a.Marks[i].AtS-a.Marks[i-1].AtS >= 2 && a.Timeline.Events[1].AtS <= a.Marks[i-1].AtS {
					s.Facts["app.timeline_cached"] = "true"
					break
				}
			}
		}
	}
	if x := a.Artwork; x != nil {
		s.Facts["app.icon"] = x.Icon.State
		s.Facts["app.hero"] = x.Hero.State
		for key, result := range map[string]string{"app.icon_remote": x.Icon.Remote, "app.hero_remote": x.Hero.Remote} {
			if result != "" {
				s.Facts[key] = result
			}
			if result == "http" || result == "failed" || result == "invalid" {
				s.Status = "warn"
			}
		}
		if x.Icon.State == "invalid" || x.Hero.State == "invalid" {
			s.Facts["app.image_invalid"] = "true"
			s.Status = "warn"
		}
	}
	s.Facts["app.samples"] = strconv.Itoa(len(a.Samples))
	s.Facts["app.marks"] = strconv.Itoa(len(a.Marks))
	if len(a.Marks) > 0 {
		s.Facts["app.marked"] = "true"
	}
	if slices.ContainsFunc(a.Marks, func(m AppMark) bool { return m.WebErrors > 0 }) {
		s.Facts["app.web_error_near_mark"] = "true"
		s.Status = "warn"
	}
	if a.Profile != "" {
		s.Facts["app.profile"] = a.Profile
	}
	checks, timeouts := 0, 0
	for i, x := range a.Samples {
		if x.Window != "" {
			checks++
		}
		if x.Window == "timeout" {
			timeouts++
			if i > 0 && x.Repeated && (len(a.Marks) == 0 || slices.ContainsFunc(a.Marks, func(m AppMark) bool {
				return m.near(a.Samples[i-1].AtS) && m.near(x.AtS)
			})) {
				s.Facts["app.window_slow"] = "true"
				s.Status = "warn"
			}
		}
	}
	s.Facts["app.window_checks"] = strconv.Itoa(checks)
	s.Facts["app.window_timeouts"] = strconv.Itoa(timeouts)
	content, checked := 0, 0
	for _, srv := range servers {
		if srv.Content && !srv.Ad {
			content++
			if srv.Checked {
				checked++
			}
		}
	}
	s.Facts["app.content"] = strconv.Itoa(content)
	s.Facts["app.content_checked"] = strconv.Itoa(checked)
	if a.Partial || len(a.Samples) == 0 {
		s.Status = "warn"
	}
}
