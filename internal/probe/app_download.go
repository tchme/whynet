package probe

import (
	"errors"
	"math"
	"sync"
	"time"

	"whynet/internal/etw"
)

// The helper sends 100 ms totals. Use complete seconds only, excluding the
// leading bucket and the final two seconds (ETW buffers and pipe flush).
type DownloadResult struct {
	State   string           `json:"state"`
	Samples []DownloadSample `json:"samples,omitempty"`
	Peak    int64            `json:"peak_bps"`
	Pauses  []DownloadPause  `json:"pauses,omitempty"`
	Partial bool             `json:"partial,omitempty"`
}
type DownloadSample struct {
	End  int       `json:"end_s"`
	Rate int64     `json:"receive_bps"`
	CPU  int       `json:"cpu_pct"`
	Disk *DiskRate `json:"pc_disk,omitempty"`
}
type DownloadPause struct {
	From   int   `json:"from_s"`
	To     int   `json:"to_s"`
	Before int64 `json:"before_bps"`
	Lowest int64 `json:"lowest_bps"`
	CPU    int   `json:"busy_cpu_samples"`
	Disk   int   `json:"busy_disk_samples"`
}
type downloadOwners struct {
	at   time.Time
	pids map[uint32]bool
}
type DownloadRecorder struct {
	mu      sync.Mutex
	owners  []downloadOwners
	totals  [120]int64
	state   string
	clipped bool
	stop    func() error
}

func StartDownload() *DownloadRecorder {
	d := &DownloadRecorder{state: "recorded"}
	stop, err := etw.Stream(etw.Handlers{Receive: d.add}, 3*time.Minute)
	if err != nil {
		d.state = "failed"
		if errors.Is(err, etw.ErrDeclined) {
			d.state = "declined"
		}
	} else {
		d.stop = stop
	}
	return d
}

func (d *DownloadRecorder) Close() {
	if d != nil && d.stop != nil {
		if err := d.stop(); err != nil {
			d.mu.Lock()
			d.state = "failed"
			d.mu.Unlock()
		}
		d.stop = nil
	}
}

func (d *DownloadRecorder) set(at time.Time, pids map[uint32]bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.owners = append(d.owners, downloadOwners{at, pids})
}

func (d *DownloadRecorder) add(r etw.Traffic) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.Bytes < 0 {
		d.clipped = true
		return
	}
	if len(d.owners) == 0 {
		return
	}
	elapsed := r.Time.Sub(d.owners[0].at)
	if elapsed < 0 || elapsed >= time.Duration(len(d.totals))*time.Second {
		return
	}
	for i := len(d.owners) - 1; i >= 0; i-- {
		p := d.owners[i]
		if !p.at.After(r.Time) {
			if p.pids[r.PID] {
				d.totals[elapsed/time.Second] += r.Bytes
			}
			return
		}
	}
}

// Only report seconds whose process group was observable throughout. An
// exited app or a failed process snapshot cannot establish a zero rate.
func (d *DownloadRecorder) rate(end int) int64 {
	if len(d.owners) == 0 || end < 2 || end > len(d.totals) {
		return -1
	}
	start := d.owners[0].at.Add(time.Duration(end-1) * time.Second)
	for i, p := range d.owners {
		if len(p.pids) == 0 && p.at.Before(start.Add(time.Second)) && (i+1 == len(d.owners) || d.owners[i+1].at.After(start)) {
			return -1
		}
	}
	return d.totals[end-1]
}

// Latest returns a fully buffered second for the recording screen.
func (d *DownloadRecorder) Latest(now time.Time) (string, int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state != "recorded" || len(d.owners) == 0 || d.clipped {
		return d.state, -1
	}
	return d.state, d.rate(int(now.Sub(d.owners[0].at)/time.Second) - 2)
}

func (d *DownloadRecorder) result(dur time.Duration, a *AppActivity) *DownloadResult {
	d.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	r := &DownloadResult{State: d.state, Partial: d.clipped || a.Partial}
	if r.State != "recorded" {
		return r
	}
	// Associate each receive interval with the closest CPU/disk sample, never
	// filling missing intervals with zero. CPU is summed over the selected app.
	for end := 2; end <= min(int(dur/time.Second)-2, len(d.totals)); end++ {
		x := DownloadSample{End: end, Rate: d.rate(end), CPU: -1}
		for _, s := range a.Samples {
			if math.Abs(s.AtS-float64(end)) < 0.5 {
				x.CPU, x.Disk = s.CPU, s.Disk
				break
			}
		}
		if x.Rate < 0 {
			r.Partial = true
		}
		r.Peak = max(r.Peak, x.Rate)
		r.Samples = append(r.Samples, x)
	}
	if !d.clipped {
		r.findPauses()
	}
	return r
}

// Two active seconds, a tenfold fall lasting at least two seconds and a
// rebound. Never treat the end of a transfer as a confirmed pause.
func (r *DownloadResult) findPauses() {
	xs := r.Samples
	for i := 2; i+2 < len(xs); i++ {
		base := min(xs[i-2].Rate, xs[i-1].Rate)
		if base < 256<<10 || xs[i].Rate < 0 || xs[i].Rate > base/10 {
			continue
		}
		p := DownloadPause{From: xs[i].End - 1, Before: base, Lowest: base}
		j := i
		for ; j < len(xs) && xs[j].Rate >= 0 && xs[j].Rate <= base/10; j++ {
			s := xs[j]
			p.Lowest = min(p.Lowest, s.Rate)
			if s.CPU >= 80 {
				p.CPU++
			}
			if s.Disk != nil && s.Disk.Busy != nil && *s.Disk.Busy >= 85 {
				p.Disk++
			}
		}
		if j-i >= 2 && j < len(xs) && xs[j].Rate >= base/2 {
			p.To = xs[j].End - 1
			r.Pauses = append(r.Pauses, p)
		}
		i = j - 1
	}
}
