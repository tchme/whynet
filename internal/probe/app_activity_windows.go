package probe

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	appKernel      = windows.NewLazySystemDLL("kernel32.dll")
	getProcessIO   = appKernel.NewProc("GetProcessIoCounters")
	getThreadTimes = appKernel.NewProc("GetThreadTimes")
	threadOwner    = appKernel.NewProc("GetProcessIdOfThread")
	messageTimeout = user32.NewProc("SendMessageTimeoutW")
	isIconic       = user32.NewProc("IsIconic")
	titleLength    = user32.NewProc("GetWindowTextLengthW")
)

const (
	windowWait         = 350 * time.Millisecond
	maxSampleProcesses = 32
	maxSampleThreads   = 1024
)

// The TCP loop never waits for a window, disk counter or file. The worker owns
// its state until it sends the result, including on early stop or failed access.
type activityWorker struct {
	marks   *AppMarks
	rolling atomic.Pointer[watchActivity]
	pids    chan map[uint32]bool
	stop    chan time.Time
	result  chan *AppActivity
	last    atomic.Pointer[AppActivity]
	profile string
}

func startActivity(marks *AppMarks, exe string, pids map[uint32]bool) *activityWorker {
	w := &activityWorker{marks: marks, pids: make(chan map[uint32]bool, 1), stop: make(chan time.Time, 1),
		result: make(chan *AppActivity, 1), profile: appProfile(exe)}
	go w.run(marks.start, exe, pids)
	return w
}

func (w *activityWorker) update(pids map[uint32]bool) {
	select {
	case w.pids <- pids:
	default:
	}
}

func (w *activityWorker) finish(end time.Time) *AppActivity {
	w.stop <- end
	if w.marks != nil && w.marks.watch {
		from, _ := w.marks.bounds(end)
		partial := false
		select {
		case out := <-w.result:
			partial = out.Partial
		case <-time.After(750 * time.Millisecond):
			partial = true
		}
		a := w.rolling.Load().result(w.marks.start, from, end, w.profile)
		a.Partial = a.Partial || partial
		return a
	}
	select {
	case a := <-w.result:
		return a
	case <-time.After(750 * time.Millisecond):
		if last := w.last.Load(); last != nil {
			// A slow disk or module snapshot must not discard earlier samples.
			a := *last
			a.Partial = true
			return &a
		}
		return &AppActivity{Profile: w.profile, Partial: true}
	}
}

// Samples and error times are append-only. Copy the running totals and
// module labels, which are updated in place by the next observation.
func (w *activityWorker) checkpoint(data AppActivity) {
	data.Processes = slices.Clone(data.Processes)
	data.Modules = slices.Clone(data.Modules)
	if data.Steam != nil {
		st := *data.Steam
		data.Steam = &st
	}
	w.last.Store(&data)
}

func (w *activityWorker) run(start time.Time, exe string, pids map[uint32]bool) {
	s := newAppSampler(start, exe)
	var ring watchActivity
	var lastScan time.Time
	defer func() {
		if recover() != nil {
			s.data.Partial = true
		}
		w.result <- &s.data
	}()
	var steam *steamReader
	if strings.EqualFold(exe, "steam.exe") {
		for pid := range pids {
			path := procPath(pid)
			if strings.EqualFold(filepath.Base(path), "steam.exe") && localDrive(path) {
				steam = openSteam(filepath.Dir(path))
				if steam != nil {
					defer steam.root.Close()
					s.data.Steam = &steam.data
				}
				break
			}
		}
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var disk diskQuery
	defer disk.close()
	var end time.Time
	for end.IsZero() {
		select {
		case end = <-w.stop:
			continue
		default:
		}
		now := time.Now()
		if !w.marks.watch && now.Sub(start) > 3*time.Minute {
			s.data.Partial = true
			return
		}
		from, _ := w.marks.bounds(now)
		if w.marks.watch && now.Sub(lastScan) >= 15*time.Second {
			lastScan = now
			s.scanned = map[counterID]bool{}
			s.data.Modules = nil
			s.data.Scanned = 0
		}
		if steam != nil {
			if w.marks.watch {
				steam.expire(sec(from.Sub(start)))
			}
			steam.poll(sec(now.Sub(start)))
		}
		readings := s.counters(exe, pids, now)
		var hwnd uintptr
		var state string
		if !s.last.at.IsZero() {
			hwnd, state, readings.windowMs = windowResponse(readings.procs)
		}
		if w.marks.watch {
			ring.add(from, watchReading{readings, hwnd, state, disk.read(), maps.Clone(s.scanned), slices.Clone(s.data.Modules), s.data.Partial})
			s.data.Partial = false
			s.last = readings
			w.rolling.Store(ring.snapshot(s.data.Steam))
		} else {
			s.add(readings, hwnd, state, disk.read())
			w.checkpoint(s.data)
		}
		select {
		case end = <-w.stop:
		case <-tick.C:
			select {
			case pids = <-w.pids:
			default:
			}
		}
	}
	if steam != nil {
		steam.poll(sec(end.Sub(start)))
		from, _ := w.marks.bounds(end)
		steam.sampleCache(from)
	}
	if w.marks.watch {
		w.rolling.Store(ring.snapshot(s.data.Steam))
	}
}

func localDrive(path string) bool {
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || !filepath.IsAbs(path) {
		return false
	}
	root, err := windows.UTF16PtrFromString(volume + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_FIXED
}

func fileTicks(t windows.Filetime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}

func (s *appSampler) counters(exe string, pids map[uint32]bool, now time.Time) counterSnapshot {
	snap := counterSnapshot{at: now, procs: make(map[counterID]*processCounters)}
	byPID := map[uint32]*processCounters{}
	ids := make([]uint32, 0, len(pids))
	for pid := range pids {
		ids = append(ids, pid)
	}
	slices.Sort(ids)
	if len(ids) > maxSampleProcesses {
		ids = ids[:maxSampleProcesses]
		s.data.Partial = true
	}
	for _, pid := range ids {
		id, p, path := processReading(exe, pid)
		if p == nil {
			s.data.Partial = true
			continue
		}
		snap.procs[id], byPID[pid] = p, p
		if !s.scanned[id] || len(s.data.Samples)%15 == 14 {
			if names, ok := loadedModules(pid, path); ok {
				s.modules(id, names)
			}
		}
	}
	if len(byPID) == 0 || !readThreads(byPID) {
		s.data.Partial = true
	}
	return snap
}

func processReading(exe string, pid uint32) (counterID, *processCounters, string) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return counterID{}, nil, ""
	}
	defer windows.CloseHandle(h)
	var born, exit, k, u windows.Filetime
	if windows.GetProcessTimes(h, &born, &exit, &k, &u) != nil {
		return counterID{}, nil, ""
	}
	path := processPath(h)
	name := filepath.Base(path)
	p := &processCounters{cpu: fileTicks(k) + fileTicks(u), read: -1, write: -1, threads: map[counterID]uint64{}}
	if strings.EqualFold(name, exe) || strings.EqualFold(launcherParent[strings.ToLower(name)], exe) {
		p.exe = name
	}
	var io [6]uint64 // IO_COUNTERS: three operation counts, then three byte counts
	if ok, _, _ := getProcessIO.Call(uintptr(h), uintptr(unsafe.Pointer(&io))); ok != 0 {
		p.read, p.write = int64(io[3]), int64(io[4])
	}
	return counterID{pid, fileTicks(born)}, p, path
}

func readThreads(procs map[uint32]*processCounters) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	e := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	n := 0
	for err = windows.Thread32First(snap, &e); err == nil; err = windows.Thread32Next(snap, &e) {
		if p := procs[e.OwnerProcessID]; p != nil {
			if n >= maxSampleThreads {
				return false
			}
			n++
			readThread(p, e.OwnerProcessID, e.ThreadID)
		}
	}
	return n > 0
}

func readThread(p *processCounters, pid, tid uint32) {
	h, err := windows.OpenThread(windows.THREAD_QUERY_LIMITED_INFORMATION, false, tid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	owner, _, _ := threadOwner.Call(uintptr(h))
	if uint32(owner) != pid {
		return
	}
	var born, exit, k, u windows.Filetime
	if ok, _, _ := getThreadTimes.Call(uintptr(h), uintptr(unsafe.Pointer(&born)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u))); ok != 0 {
		p.threads[counterID{tid, fileTicks(born)}] = fileTicks(k) + fileTicks(u)
	}
}

// Ask a single visible, non-minimized window to process WM_NULL. Access
// denied, a gone window and an absent title are all unknown, never a timeout.
func windowResponse(procs map[counterID]*processCounters) (uintptr, string, int64) {
	owners := map[uint32]bool{}
	for id := range procs {
		owners[id.id] = true
	}
	for _, h := range append([]windows.HWND{windows.GetForegroundWindow()}, browserWindows(0)...) {
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		if !owners[pid] || !windows.IsWindowVisible(h) {
			continue
		}
		if minimized, _, _ := isIconic.Call(uintptr(h)); minimized != 0 {
			continue
		}
		if n, _, _ := titleLength.Call(uintptr(h)); n == 0 {
			continue
		}
		var result uintptr
		start := time.Now()
		const flags = 0x0001 | 0x0020 // SMTO_BLOCK | SMTO_ERRORONEXIT
		ok, _, err := messageTimeout.Call(uintptr(h), 0, 0, 0, flags, uintptr(windowWait/time.Millisecond), uintptr(unsafe.Pointer(&result)))
		if ok != 0 {
			return uintptr(h), "ok", max(1, (time.Since(start) + time.Millisecond - 1).Milliseconds())
		}
		if err == windows.ERROR_TIMEOUT || err == windows.Errno(0) && time.Since(start) >= windowWait {
			var current uint32
			windows.GetWindowThreadProcessId(h, &current)
			if current == pid {
				return uintptr(h), "timeout", 0
			}
		}
		return 0, "", 0
	}
	return 0, "", 0
}

func loadedModules(pid uint32, path string) ([]string, bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPMODULE|windows.TH32CS_SNAPMODULE32, pid)
	if err != nil {
		return nil, false
	}
	defer windows.CloseHandle(snap)
	e := windows.ModuleEntry32{Size: uint32(windows.SizeofModuleEntry32)}
	var names []string
	for err = windows.Module32First(snap, &e); err == nil; err = windows.Module32Next(snap, &e) {
		name := strings.ToLower(windows.UTF16ToString(e.Module[:]))
		var product string
		if name == "version.dll" || name == "millennium.dll" || name == "millennium64.dll" {
			dll := windows.UTF16ToString(e.ExePath[:])
			if strings.EqualFold(filepath.Dir(dll), filepath.Dir(path)) && localDrive(dll) {
				product = moduleProduct(dll)
			}
		}
		if label := knownModule(name, product); label != "" {
			names = append(names, label)
		}
	}
	return names, err == windows.ERROR_NO_MORE_FILES
}

// Read the version resource as data. Never load a target's DLL.
func moduleProduct(path string) string {
	n, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || n == 0 || n > 1<<20 {
		return ""
	}
	b := make([]byte, n)
	base := unsafe.Pointer(&b[0])
	if windows.GetFileVersionInfo(path, 0, n, base) != nil {
		return ""
	}
	var tr *[2]uint16
	var size uint32
	if windows.VerQueryValue(base, `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &size) != nil || tr == nil || size < 4 {
		return ""
	}
	key := fmt.Sprintf(`\StringFileInfo\%04x%04x\ProductName`, tr[0], tr[1])
	var value *uint16
	if windows.VerQueryValue(base, key, unsafe.Pointer(&value), &size) != nil || value == nil || size == 0 || size > 128 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice(value, size))
}
