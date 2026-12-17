package probe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestAppWindowsReadOwnCounters(t *testing.T) {
	pid := uint32(os.Getpid())
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	id, p, _ := processReading(filepath.Base(path), pid)
	if id.id != pid || id.born == 0 || p == nil || p.read < 0 || p.exe == "" {
		t.Fatalf("self counters %v %+v", id, p)
	}
	if !readThreads(map[uint32]*processCounters{pid: p}) || len(p.threads) == 0 {
		t.Fatal("own thread times unavailable")
	}
	_, other, _ := processReading("NotMyProgram.exe", pid)
	if other == nil || other.exe != "" {
		t.Fatal("incidental helper name retained")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	prod := moduleProduct(filepath.Join(dir, "version.dll"))
	if prod == "" || knownModule("version.dll", prod) != "" {
		t.Errorf("system VERSION.dll metadata %q", prod)
	}
	if localDrive(`\\server\share\steam.exe`) || localDrive(`relative\steam.exe`) {
		t.Error("non-local path accepted")
	}
}

func TestActivityCheckpoint(t *testing.T) {
	w := activityWorker{}
	data := AppActivity{Processes: []AppProcess{{PeakCPU: 10}}, Modules: []string{"Millennium"},
		Steam: &SteamActivity{Logs: 2}, Samples: []AppSample{{AtS: 1, Thread: 45}}}
	w.checkpoint(data)
	data.Processes[0].PeakCPU = 90
	data.Modules[0] = "changed"
	data.Steam.LogGap = true
	data.Samples = append(data.Samples, AppSample{AtS: 2})
	old := w.last.Load()
	if old.Processes[0].PeakCPU != 10 || old.Modules[0] != "Millennium" || old.Steam.LogGap || len(old.Samples) != 1 {
		t.Fatalf("snapshot was changed %+v", old)
	}
}

func TestRecordAppStop(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	marks := NewAppMarks()
	marks.Mark()
	rec, err := RecordApp(t.Context(), filepath.Base(path), nil, nil, marks, done, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Activity == nil || len(rec.Activity.Marks) != 1 || marks.Mark() != 0 || rec.Started.IsZero() || rec.Duration < 0 {
		t.Fatalf("recording %+v", rec)
	}
	if _, err := RecordApp(t.Context(), strings.Repeat("a", 64)+".exe", nil, nil, NewAppMarks(), done, nil); err == nil {
		t.Error("absent process accepted")
	}
	if time.Since(rec.Started) > 5*time.Second {
		t.Error("slow stop")
	}
}
