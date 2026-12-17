package probe

import (
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestAppCountersAndWindow(t *testing.T) {
	t0 := time.Unix(100, 0)
	s := newAppSampler(t0, "steam.exe")
	id, thread := counterID{1, 100}, counterID{2, 150}
	sample := func(second int, born, cpu, tid, load uint64, read, write int64, hwnd uintptr, state string) {
		proc := &processCounters{exe: "steamwebhelper.exe", cpu: cpu, read: read, write: write, threads: map[counterID]uint64{{thread.id, tid}: load}}
		s.add(counterSnapshot{at: t0.Add(time.Duration(second) * time.Second), procs: map[counterID]*processCounters{{id.id, born}: proc}}, hwnd, state, nil)
	}
	sample(0, 100, 1_000_000, 150, 500_000, 100, 100, 0, "")
	if len(s.data.Samples) != 0 {
		t.Fatal("baseline counted as zero load")
	}
	sample(1, 100, 14_000_000, 150, 9_500_000, 500, 700, 17, "timeout")
	x := s.data.Samples[0]
	if x.CPU != 130 || x.Thread != 90 || x.ThreadNumber != 1 || x.ReadBytes != 400 || x.WriteBytes != 600 || x.Repeated {
		t.Fatalf("first delta %+v", x)
	}
	sample(2, 100, 16_000_000, 200, 11_500_000, 600, 900, 18, "timeout")
	if x := s.data.Samples[1]; x.Thread != -1 || x.Repeated {
		t.Errorf("different TID lifetime or HWND was compared: %+v", x)
	}
	sample(3, 100, 17_000_000, 200, 12_500_000, 900, 1000, 18, "timeout")
	if !s.data.Samples[2].Repeated || s.data.Samples[2].ThreadNumber != 2 {
		t.Error("missed repeated timeout")
	}
	if p := s.data.Processes[0]; p.PeakCPU != 130 || p.PeakThread != 90 || p.ReadBytes != 800 || p.WriteBytes != 900 {
		t.Errorf("totals %+v", p)
	}
	sample(4, 300, 30_000_000, 200, 20_000_000, 1900, 1900, 0, "")
	if x := s.data.Samples[3]; x.CPU != -1 || x.Thread != -1 || x.ReadBytes != -1 || x.Repeated {
		t.Errorf("PID reuse %+v", x)
	}
	sample(5, 300, 29_000_000, 200, 19_000_000, 3, 7, 18, "timeout")
	if x := s.data.Samples[4]; x.CPU != -1 || x.Thread != -1 || x.ReadBytes != -1 || x.Repeated {
		t.Errorf("counters went backwards %+v", x)
	}
	sample(9, 300, 30_000_000, 200, 20_000_000, 4, 8, 18, "timeout")
	if s.data.Samples[5].Repeated {
		t.Error("missing intervals joined into a hang")
	}
	sample(10, 300, 32_000_000, 200, 22_000_000, 5, 9, 18, "ok")
	if s.data.Samples[5].ThreadNumber != s.data.Samples[6].ThreadNumber || s.data.Samples[6].ThreadNumber == 0 {
		t.Error("same thread was assigned different numbers")
	}
}

func TestAppMarkIntervals(t *testing.T) {
	a := &AppActivity{Profile: "steam", Marks: []AppMark{{AtS: 20}, {AtS: 50}},
		Steam: &SteamActivity{NetworkAtS: []float64{9.9, 10, 21.1}, TLSAtS: []float64{21}, DetailsAtS: []float64{20}},
		Samples: []AppSample{
			{AtS: 9.9, CPU: 900, Thread: 100, ReadBytes: 1000, Window: "timeout", Repeated: true},
			{AtS: 10, CPU: 30, Thread: 27, ThreadProcess: 1, ReadBytes: 30, WriteBytes: 3, Window: "ok", Disk: &DiskRate{Read: 900}},
			{AtS: 20, CPU: 130, Thread: 92, ThreadProcess: 2, ReadBytes: 5, WriteBytes: 2, Window: "timeout", Disk: &DiskRate{Write: 600}},
			{AtS: 21, CPU: 20, Thread: 18, Window: "timeout", Repeated: true},
			{AtS: 21.1, CPU: 500, Thread: 99, Window: "timeout"},
		}}
	servers := []*AppServer{
		{Waits: []AppInterval{{1, 9.9}, {3, 25}, {21, 22}}, CutAtS: []float64{9, 11, 21.1}, Content: true, Checked: true},
		{Ad: true, Waits: []AppInterval{{11, 12}}, CutAtS: []float64{20}, Content: true},
	}
	udp := UDPRecording{State: "recorded", Servers: []*UDPServer{
		{Steady: true, gapIntervals: []AppInterval{{9, 10}, {20, 21}, {21.1, 22}}},
		{gapIntervals: []AppInterval{{19, 20}}},
	}}
	step := &Step{Facts: map[string]string{}}
	activityFacts(step, a, servers, udp)
	a.correlate(servers, udp) // language changes, retries must not double count
	m := a.Marks[0]
	if m.Samples != 3 || m.CPU != 130 || m.Thread != 92 || m.ThreadProcess != 2 || m.ReadBytes != 35 || m.WriteBytes != 5 ||
		m.WindowChecks != 3 || m.Timeouts != 2 || m.Stuck != 2 || m.Cut != 1 || m.Gaps != 2 || m.WebErrors != 2 ||
		m.Disk == nil || *m.Disk != (DiskRate{Read: 900, Write: 600}) {
		t.Fatalf("interval %+v", m)
	}
	if n := a.Marks[1]; n.Samples != 0 || n.CPU != -1 || n.Thread != -1 || n.ReadBytes != -1 || n.Disk != nil || n.Timeouts+n.Gaps+n.WebErrors != 0 {
		t.Errorf("unknown interval %+v", n)
	}
	if step.Facts["app.web_error_near_mark"] != "true" || step.Facts["app.window_slow"] != "true" ||
		step.Facts["app.content"] != "1" || step.Facts["app.content_checked"] != "1" {
		t.Errorf("facts %v", step.Facts)
	}
	a.Marks = a.Marks[1:]
	step = &Step{Facts: map[string]string{}}
	activityFacts(step, a, servers, udp)
	if step.Facts["app.window_slow"] != "" || step.Facts["app.web_error_near_mark"] != "" {
		t.Fatalf("old activity blamed: %v", step.Facts)
	}
}

func TestAppMarksStopAndDebounce(t *testing.T) {
	m := NewAppMarks()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { m.Mark() })
	}
	wg.Wait()
	if got := m.finish(); len(got) != 1 {
		t.Errorf("duplicate marks: %+v", got)
	}
	if m.Mark() != 0 || len(m.finish()) != 1 {
		t.Error("mark accepted during checks")
	}
}

func TestAppModuleLabels(t *testing.T) {
	for _, test := range []struct{ name, product, want string }{
		{"VERSION.dll", "Microsoft® Windows® Operating System", ""},
		{"version.dll", "", ""}, {"version.dll", "Millennium Webhelper Hook", "Millennium"},
		{"app.dll", "Millennium", ""}, {"RTSSHooks64.DLL", "", "RivaTuner Statistics Server"},
		{"discordhook.dll", "", "Discord Overlay"}, {"something-private.dll", "", ""},
	} {
		if got := knownModule(test.name, test.product); got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
	s := newAppSampler(time.Now(), "Steam.exe")
	s.modules(counterID{1, 1}, []string{"Millennium", "Discord Overlay"})
	s.modules(counterID{1, 1}, []string{"Millennium"})
	s.modules(counterID{3, 1}, []string{"Discord Overlay"})
	if s.data.Scanned != 2 || !slices.Equal(s.data.Modules, []string{"Discord Overlay", "Millennium"}) {
		t.Errorf("modules %+v", s.data)
	}
}

func TestContentProfiles(t *testing.T) {
	for _, test := range []struct {
		exe, name string
		want      bool
	}{
		{"Steam.exe", "CDN.FASTLY.STEAMSTATIC.COM.", true}, {"steamwebhelper.exe", "steamusercontent.com", true},
		{"steam.exe", "notsteamstatic.com", false}, {"steam.exe", "steamstatic.com.example.org", false},
		{"DiscordCanary.exe", "cdn.discordapp.com", true}, {"discord.exe", "discord.media", false},
		{"EpicGamesLauncher.exe", "download.epicgames.com", true}, {"Game.exe", "cdn.discordapp.com", false},
		{"Battle.net.exe", "cdn.blizzard.com", true}, {"Steam.exe", "", false},
	} {
		if contentHost(appProfile(test.exe), test.name) != test.want {
			t.Errorf("profile %+v", test)
		}
	}
	servers := []*AppServer{{Name: "generic", Conns: 25}, {Name: "content", Content: true, Conns: 1}, {Name: "stuck", Stuck: 1}}
	orderServers(servers, Markers{})
	if servers[0].Name != "stuck" || servers[1].Name != "content" {
		t.Fatal("content should follow trouble and precede bulk connections")
	}
}

func TestAppWaitLaterConnected(t *testing.T) {
	start := time.Unix(42, 0)
	r := newRecorder()
	row := tcpRow{PID: 7, Local: netip.MustParseAddrPort("192.168.1.1:54880"), Remote: netip.MustParseAddrPort("203.0.113.8:443"), State: 3}
	r.add(start, []tcpRow{row}, map[uint32]bool{7: true})
	row.State = tcpEstab
	r.add(start.Add(17*time.Second), []tcpRow{row}, map[uint32]bool{7: true})
	s := r.result(start.Add(21 * time.Second))[0]
	if s.Stuck != 0 || s.Open != 1 || s.Troubled() || !slices.Equal(s.Waits, []AppInterval{{3, 17}}) {
		t.Fatalf("%+v", s)
	}
}

func TestAppUDPEventBoundary(t *testing.T) {
	t0 := time.Unix(77, 0)
	r := NewUDPRecorder(t0)
	r.SetPIDs(map[uint32]bool{7: true})
	r.end = t0.Add(20 * time.Second)
	addr := netip.MustParseAddrPort("203.0.113.77:27015")
	for ms := 0; ms < 21000; ms += 20 {
		at := t0.Add(time.Duration(ms) * time.Millisecond)
		r.Add(at, 7, addr, 10, false)
		if ms < 8000 || ms >= 8500 {
			r.Add(at, 7, addr, 20, true)
		}
	}
	udp := UDPRecording{State: "recorded", Servers: r.Result()}
	if s := udp.Servers[0]; s.Sent != 1001 || s.Recv != 976 || !s.Steady {
		t.Fatalf("capture end %+v", s)
	}
	a := AppActivity{Marks: []AppMark{{AtS: 18.3}}}
	a.correlate(nil, udp)
	if a.Marks[0].Gaps != 1 {
		t.Fatalf("gap spanning interval: %+v", a.Marks)
	}
}
