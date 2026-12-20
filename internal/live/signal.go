package live

import (
	"context"
	"net/netip"
	"time"

	"whynet/internal/probe"
)

func signalChanges(rows []probe.TimedEvent, pct int, at time.Time) []probe.TimedEvent {
	if pct < 0 || pct > 100 || len(rows) >= 128 {
		return rows
	}
	if n := len(rows); n > 0 {
		d := rows[n-1].Value - pct
		if d < 10 && d > -10 {
			return rows
		}
	}
	return append(rows, probe.TimedEvent{Source: "network", Kind: "signal", Value: pct, At: at})
}

// A blocked WLAN driver cannot hold up an ICMP sample or closing a recording.
func watchSignal(parent context.Context, env Env, ip netip.Addr) func() []probe.TimedEvent {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan []probe.TimedEvent, 1)
	go func() {
		var signals []probe.TimedEvent
		defer func() { recover(); done <- signals }()
		ads, err := env.Adapters()
		if err != nil {
			return
		}
		guid := ""
		for _, a := range ads {
			if ipv4Gateway(a) == ip.String() {
				guid = a.GUID
				break
			}
		}
		if guid == "" {
			return
		}
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			if w, ok, err := env.WiFi(guid); ok && err == nil {
				signals = signalChanges(signals, w.Signal, time.Now())
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() []probe.TimedEvent {
		cancel()
		select {
		case s := <-done:
			return s
		case <-time.After(150 * time.Millisecond):
			return nil
		}
	}
}
