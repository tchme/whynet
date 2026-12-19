package probe

import (
	"math"
	"slices"
	"strings"
	"time"
)

// Use creation times as well as IDs. Windows can reuse both a PID and a TID
// between adjacent observations. None of these keys goes into the report.
type counterID struct {
	id   uint32
	born uint64
}

type processCounters struct {
	exe         string
	cpu         uint64 // kernel + user, in 100 ns units
	read, write int64
	threads     map[counterID]uint64
}

type counterSnapshot struct {
	at       time.Time
	windowMs int64
	procs    map[counterID]*processCounters
}

type appSampler struct {
	data     AppActivity
	start    time.Time
	last     counterSnapshot
	numbers  map[counterID]int
	threads  map[counterID]int
	scanned  map[counterID]bool
	timedOut uintptr
}

func newAppSampler(start time.Time, exe string) *appSampler {
	return &appSampler{data: AppActivity{Profile: appProfile(exe)}, start: start,
		numbers: map[counterID]int{}, threads: map[counterID]int{}, scanned: map[counterID]bool{}}
}

func cpuPercent(before, after uint64, elapsed time.Duration) int {
	if after < before || elapsed < 100*time.Millisecond {
		return -1
	}
	return int(math.Round(float64(after-before) * 10000 / float64(elapsed)))
}

func (s *appSampler) add(now counterSnapshot, window uintptr, state string, disk *DiskRate) {
	last := s.last
	s.last = now
	if last.at.IsZero() {
		return
	}
	elapsed := now.at.Sub(last.at)
	x := AppSample{AtS: sec(now.at.Sub(s.start)), CPU: -1, Thread: -1, ReadBytes: -1, WriteBytes: -1, Disk: disk, Window: state}
	x.WindowMs = now.windowMs
	x.Repeated = state == "timeout" && window != 0 && s.timedOut == window && elapsed <= 2*time.Second
	s.timedOut = 0
	if state == "timeout" {
		s.timedOut = window
	}
	var busiest counterID
	for id, cur := range now.procs {
		prev := last.procs[id]
		if prev == nil {
			continue
		}
		num := s.numbers[id]
		if num == 0 {
			if len(s.numbers) >= 128 {
				s.data.Partial = true
				continue
			}
			num = len(s.numbers) + 1
			s.numbers[id] = num
			s.data.Processes = append(s.data.Processes, AppProcess{Number: num, Exe: cur.exe, PeakCPU: -1, PeakThread: -1, ReadBytes: -1, WriteBytes: -1})
		}
		p := &s.data.Processes[num-1]
		if cpu := cpuPercent(prev.cpu, cur.cpu, elapsed); cpu >= 0 {
			p.PeakCPU = max(p.PeakCPU, cpu)
			x.CPU = max(0, x.CPU) + cpu
		}
		for thread, ticks := range cur.threads {
			if before, ok := prev.threads[thread]; ok {
				load := min(100, cpuPercent(before, ticks, elapsed))
				p.PeakThread = max(p.PeakThread, load)
				if load > x.Thread || load > 0 && load == x.Thread && thread.id < busiest.id {
					x.Thread, x.ThreadProcess, busiest = load, num, thread
				}
			}
		}
		if prev.read >= 0 && prev.write >= 0 && cur.read >= prev.read && cur.write >= prev.write {
			read, write := cur.read-prev.read, cur.write-prev.write
			p.ReadBytes, p.WriteBytes = max(0, p.ReadBytes)+read, max(0, p.WriteBytes)+write
			x.ReadBytes, x.WriteBytes = max(0, x.ReadBytes)+read, max(0, x.WriteBytes)+write
		}
	}
	if x.Thread > 0 {
		if s.threads[busiest] == 0 {
			s.threads[busiest] = len(s.threads) + 1
		}
		x.ThreadNumber = s.threads[busiest]
	}
	s.data.Samples = append(s.data.Samples, x)
}

// A bare "version.dll" is normally Windows itself. Report Millennium only
// with its own product metadata. Never expose the inventory of other DLLs.
func knownModule(name, product string) string {
	switch strings.ToLower(name) {
	case "version.dll", "millennium.dll", "millennium64.dll":
		if strings.EqualFold(product, "Millennium Webhelper Hook") || strings.EqualFold(product, "Millennium") {
			return "Millennium"
		}
	case "rtsshooks.dll", "rtsshooks64.dll":
		return "RivaTuner Statistics Server"
	case "discordhook.dll", "discordhook64.dll":
		return "Discord Overlay"
	case "gameoverlayrenderer.dll", "gameoverlayrenderer64.dll":
		return "Steam Overlay"
	case "nvspcap.dll", "nvspcap64.dll":
		return "NVIDIA Overlay"
	case "reshade32.dll", "reshade64.dll":
		return "ReShade"
	}
	return ""
}

func (s *appSampler) modules(id counterID, names []string) {
	if !s.scanned[id] {
		s.data.Scanned++
		s.scanned[id] = true
	}
	for _, name := range names {
		if name != "" && !slices.Contains(s.data.Modules, name) {
			s.data.Modules = append(s.data.Modules, name)
		}
	}
	slices.Sort(s.data.Modules)
}
