package health

import (
	"context"
	"math"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/windows"

	"whynet/internal/live"
	"whynet/internal/probe"
)

// Optional ETW is a separate, one-run choice. The interface totals below
// always run, including when a user declines the request for permission.
type backgroundMeter interface {
	Close() error
	Summary(time.Time, time.Time, []live.TrafficPoint) *live.TrafficSummary
}

func openMeter() backgroundMeter {
	m := live.NewBackgroundMeter(uint32(os.Getpid()))
	_ = m.Open(30*time.Second, nil) // Summary includes declined, failed or interrupted.
	return m
}

type missingMeter struct{}

func (missingMeter) Close() error { return nil }
func (missingMeter) Summary(time.Time, time.Time, []live.TrafficPoint) *live.TrafficSummary {
	return &live.TrafficSummary{State: "failed"}
}

// Do not allow waiting for the optional prompt to consume the sample.
// A helper arriving after cancellation is always stopped by its owner.
func startMeter(parent context.Context, open func() backgroundMeter) backgroundMeter {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	ready := make(chan backgroundMeter)
	go func() {
		var m backgroundMeter
		defer func() {
			recover()
			if m == nil {
				m = missingMeter{}
			}
			select {
			case ready <- m:
			case <-ctx.Done():
				m.Close()
			}
		}()
		m = open()
	}()
	select {
	case m := <-ready:
		return m
	case <-ctx.Done():
		return missingMeter{}
	}
}

type octets struct{ down, up, receiveSpeed, sendSpeed uint64 }

func readOctets(luid uint64) (octets, bool) {
	row := windows.MibIfRow2{InterfaceLuid: luid}
	if luid == 0 || windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) != nil || row.OperStatus != windows.IfOperStatusUp {
		return octets{}, false
	}
	return octets{row.InOctets, row.OutOctets, row.ReceiveLinkSpeed, row.TransmitLinkSpeed}, true
}

type LinkSample struct {
	At       time.Time `json:"at"`
	Millis   int64     `json:"elapsed_ms"`
	Down     int64     `json:"down_bytes_s"`
	Up       int64     `json:"up_bytes_s"`
	DownLink uint64    `json:"link_down_bps,omitempty"`
	UpLink   uint64    `json:"link_up_bps,omitempty"`
}

type LinkActivity struct {
	Samples  []LinkSample         `json:"samples"`
	Gaps     int                  `json:"gaps"`
	PeakDown int64                `json:"peak_down_bytes_s"`
	PeakUp   int64                `json:"peak_up_bytes_s"`
	Busy     int                  `json:"busy_samples"`
	Apps     *live.TrafficSummary `json:"background,omitempty"`
}

func intervalRate(a, b octets, from, to time.Time) (LinkSample, bool) {
	dt := to.Sub(from)
	if dt <= 0 || b.down < a.down || b.up < a.up {
		return LinkSample{}, false
	}
	rate := func(n uint64) int64 { return int64(math.Round(float64(n) / dt.Seconds())) }
	s := LinkSample{At: from, Millis: dt.Milliseconds(), Down: rate(b.down - a.down), Up: rate(b.up - a.up)}
	if s.Down < 0 || s.Up < 0 {
		return LinkSample{}, false
	}
	if a.receiveSpeed == b.receiveSpeed && b.receiveSpeed != math.MaxUint64 {
		s.DownLink = b.receiveSpeed
	}
	if a.sendSpeed == b.sendSpeed && b.sendSpeed != math.MaxUint64 {
		s.UpLink = b.sendSpeed
	}
	return s, true
}

func (a *LinkActivity) add(s LinkSample) {
	a.Samples = append(a.Samples, s)
	a.PeakDown = max(a.PeakDown, s.Down)
	a.PeakUp = max(a.PeakUp, s.Up)
	// A fraction of the negotiated *link*, not the ISP's plan.
	if s.DownLink > 0 && float64(s.Down)*8 >= 0.8*float64(s.DownLink) || s.UpLink > 0 && float64(s.Up)*8 >= 0.8*float64(s.UpLink) {
		a.Busy++
	}
}

func trafficStep(ctx context.Context, env networkEnv, ad *probe.Adapter, echoes func() *EchoSeries, meter backgroundMeter, s *probe.Step) {
	var a LinkActivity
	from := time.Now()
	if ad != nil {
		prev, ok := env.counts(ad.LUID)
		at := time.Now()
		for range 8 {
			if !waitFor(ctx, at.Add(env.counterInterval)) {
				break
			}
			next, valid := env.counts(ad.LUID)
			now := time.Now()
			sample, measured := intervalRate(prev, next, at, now)
			if ok && valid && measured && now.Sub(at) < 2*env.counterInterval {
				a.add(sample)
			} else {
				a.Gaps++
			}
			at, prev, ok = now, next, valid
		}
	}
	if meter != nil {
		points := echoes().trafficPoints()
		a.Apps = meter.Summary(from, time.Now(), points)
		if a.Apps == nil || a.Apps.State != "recorded" && a.Apps.State != "empty" {
			s.Status = "warn"
		}
	}
	if len(a.Samples) == 0 {
		s.Status = "error"
	} else if a.Gaps > 0 {
		s.Status = "warn"
	}
	s.Evidence["traffic"] = &a
	if len(a.Samples) > 0 {
		s.Facts["health.peak_down_kbps"] = strconv.FormatInt(a.PeakDown/125, 10)
		s.Facts["health.peak_up_kbps"] = strconv.FormatInt(a.PeakUp/125, 10)
		s.Facts["health.link_busy"] = strconv.FormatBool(a.Busy >= 2)
	}
	if a.Apps != nil {
		s.Facts["health.app_meter"] = a.Apps.State
	}
}
