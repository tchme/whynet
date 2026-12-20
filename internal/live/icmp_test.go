package live

import (
	"net/netip"
	"testing"
	"time"
)

// The real ICMP calls, against loopback: no network or admin rights needed.
func TestSystemEchoLoopback(t *testing.T) {
	lo := netip.MustParseAddr("127.0.0.1")
	r, ok, err := systemEcho(lo, 0, time.Second)
	if err != nil || !ok || r.Kind != "reply" || r.From != lo || r.RTT < 0 || r.RTT > 100*time.Millisecond {
		t.Fatalf("ping 127.0.0.1: %+v ok=%v err=%v", r, ok, err)
	}
	// TTL 1 still reaches loopback: the target itself answers.
	if r, ok, err := systemEcho(lo, 1, time.Second); err != nil || !ok || r.Kind != "reply" {
		t.Fatalf("ttl 1 to 127.0.0.1: %+v ok=%v err=%v", r, ok, err)
	}
	if _, _, err := systemEcho(netip.MustParseAddr("::1"), 0, time.Second); err == nil {
		t.Error("IPv6 should be refused")
	}
}

func TestEchoTimeoutBudget(t *testing.T) {
	for _, d := range []int{27, 51, 640} {
		if got := echoTimeout(time.Duration(d)*time.Millisecond, 1500*time.Millisecond); got != "early" {
			t.Errorf("%d ms: %s", d, got)
		}
	}
	if echoTimeout(time.Second, 1500*time.Millisecond) != "timeout" {
		t.Fatal("missed full sample")
	}
}

func TestMeasureEchoSizes(t *testing.T) {
	lo := netip.MustParseAddr("127.0.0.1")
	for _, size := range []int{60, 576, 1280, 1492, 1500} {
		if d, state := MeasureEcho(lo, size, size != 60, time.Second); state != "ok" || d < 0 {
			t.Errorf("%d-byte packet: %s (%v)", size, state, d)
		}
	}
	for _, size := range []int{-1, 0, 28, 1501, 65536} {
		if _, state := MeasureEcho(lo, size, true, time.Second); state != "unknown" {
			t.Error(size, state)
		}
	}
	if _, state := MeasureEcho(netip.IPv6Loopback(), 1280, true, time.Second); state != "unknown" {
		t.Fatal(state)
	}
}

// The hotkey registers and lets go; pressing it is left to a person (no synthetic keys).
func TestHotkeyRegisters(t *testing.T) {
	ListenHotkey(func() {}).Close()
	ListenHotkey(func() {}).Close() // freed: it can be watched again at once
	app := ListenAppHotkey(func() {})
	ListenAppHotkey(func() {}).Close() // shortcut already taken, polling still works
	app.Close()
	ListenAppHotkey(func() {}).Close()
	var none *Hotkey
	none.Close()
}
