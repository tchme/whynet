package probe

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"whynet/internal/etw"
)

func TestDownloadIntervalsAndCounters(t *testing.T) {
	start := time.Now().Truncate(time.Second)
	d := &DownloadRecorder{state: "recorded"}
	d.set(start, map[uint32]bool{349001: true})
	d.set(start.Add(4*time.Second), map[uint32]bool{349002: true})
	a := &AppActivity{}
	for i, rate := range []int64{30, 12, 10, 1, 0, 9, 10, 55, 80} {
		end := i + 1
		pid := uint32(349001)
		if i >= 4 {
			pid++
		}
		at := start.Add(time.Duration(i)*time.Second + time.Millisecond)
		// Late delivery must use the process group at the event time.
		d.add(etw.Traffic{Time: at, PID: pid, Bytes: rate << 20})
		d.add(etw.Traffic{Time: at, PID: 349003, Bytes: 200 << 20})
		busy, cpu := 17, 11
		if i == 3 || i == 4 {
			busy, cpu = 94, 121
		}
		a.Samples = append(a.Samples, AppSample{AtS: float64(end) + 0.1, CPU: cpu, Disk: &DiskRate{Busy: &busy}})
	}
	if _, rate := d.Latest(start.Add(3 * time.Second)); rate != -1 {
		t.Error("counted an incomplete sample")
	}
	if _, rate := d.Latest(start.Add(4 * time.Second)); rate != 12<<20 {
		t.Error("wrong live rate", rate)
	}
	r := d.result(9*time.Second, a)
	if r.State != "recorded" || r.Peak != 12<<20 || len(r.Samples) != 6 || len(r.Pauses) != 1 {
		t.Fatalf("bad sampling %+v", r)
	}
	if p := r.Pauses[0]; p.From != 3 || p.To != 5 || p.Disk != 2 || p.CPU != 2 || p.Lowest != 0 || p.Before != 10<<20 {
		t.Fatal(p)
	}
	a.Download = r
	step := Step{Facts: map[string]string{}}
	activityFacts(&step, a, nil, UDPRecording{})
	for _, key := range []string{"app.download_cpu", "app.download_disk", "app.download_drop"} {
		if step.Facts[key] != "true" {
			t.Error("missing", key)
		}
	}
	raw, _ := json.Marshal(a.Download)
	if strings.Contains(string(raw), "34900") || strings.Contains(string(raw), "pid") {
		t.Fatal("retained process identity")
	}
}

func TestDownloadNoFalsePause(t *testing.T) {
	for _, rates := range [][]int64{
		{1, 1, 0, 0, 1}, {900, 900, 0, 0, 0}, {800, 800, 0, 650, 800}, {700, 700, 400, 310, 900},
		{900, 900, -1, 0, 900}, {500, 510, 0, 0, 50},
	} {
		r := &DownloadResult{}
		for i, v := range rates {
			r.Samples = append(r.Samples, DownloadSample{End: i + 2, Rate: v << 10})
		}
		r.findPauses()
		if len(r.Pauses) != 0 {
			t.Errorf("false pause %v", rates)
		}
	}
	d := &DownloadRecorder{state: "declined"}
	if r := d.result(time.Minute, &AppActivity{}); r.State != "declined" || len(r.Samples) != 0 {
		t.Fatal(r)
	}
	d = &DownloadRecorder{state: "recorded", stop: func() error { return errors.New("helper stopped") }}
	if r := d.result(time.Minute, &AppActivity{}); r.State != "failed" || len(r.Samples) != 0 {
		t.Fatal(r)
	}
	start := time.Now()
	d = &DownloadRecorder{state: "recorded"}
	d.set(start, map[uint32]bool{5: true})
	d.set(start.Add(3*time.Second), nil)
	d.set(start.Add(5*time.Second), map[uint32]bool{5: true})
	d.add(etw.Traffic{Bytes: -1})
	r := d.result(10*time.Second, &AppActivity{})
	if !r.Partial || r.Samples[2].Rate != -1 || r.Samples[3].Rate != -1 || r.Samples[4].Rate != 0 {
		t.Fatal(r)
	}
}
