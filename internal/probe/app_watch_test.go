package probe

import (
	"net/netip"
	"testing"
	"time"
)

func TestWatchWindow(t *testing.T) {
	m := NewWatchMarks()
	m.start = time.Now().Add(-45 * time.Minute)
	if m.Remaining() != -1 || m.Mark() != 1 || m.Mark() != 0 {
		t.Fatal("expected single trigger")
	}
	from, end := m.bounds(m.trigger.Add(time.Hour))
	if m.trigger.Sub(from) != time.Minute || end.Sub(m.trigger) != 10*time.Second || m.Remaining() < 9 {
		t.Fatal(from, end)
	}
	if len(m.finish()) != 1 || m.Mark() != 0 {
		t.Fatal("late mark accepted")
	}
	m = NewWatchMarks()
	start, _ := m.bounds(m.start.Add(time.Second))
	if !start.Equal(m.start) {
		t.Fatal("early mark invented time")
	}
}

func TestWatchTCP(t *testing.T) {
	begin := time.Unix(100, 0)
	ids := map[uint32]bool{100: true}
	row := tcpRow{PID: 100, Local: netip.MustParseAddrPort("192.168.1.1:42"), Remote: netip.MustParseAddrPort("203.0.113.1:443"), State: tcpEstab}
	other := row
	other.PID = 200
	other.Remote = netip.MustParseAddrPort("192.0.2.3:80")
	var ring watchTCP
	for k := 0; k < 2000; k++ {
		now := begin.Add(time.Duration(k) * appPoll)
		ring.add(now.Add(-time.Minute), now, []tcpRow{row, other}, ids, false)
	}
	if len(ring.frames) > 241 || len(ring.frames[0].rows) != 1 {
		t.Fatal("unbounded ring or foreign row")
	}
	now := begin.Add(2000 * appPoll)
	row.Remote = netip.MustParseAddrPort("203.0.113.7:443")
	row.State = tcpSynSent
	ring.add(now, now, []tcpRow{row}, ids, false)
	row.State = tcpEstab
	ring.add(now, now.Add(4*time.Second), []tcpRow{row}, ids, false)
	row.State = tcpTimeWait
	row.PID = 0
	ring.add(now, now.Add(5*time.Second), []tcpRow{row}, ids, false)
	ring.add(now, now.Add(6*time.Second), nil, ids, true)
	ss, ok, partial := ring.result(now, now.Add(7*time.Second))
	if !ok || !partial || len(ss) != 1 || ss[0].IP != "203.0.113.7" || ss[0].Cut != 0 || ss[0].WaitMs != 4000 || len(ss[0].Waits) != 1 {
		t.Fatal(ss, ok, partial)
	}
	ss, ok, _ = ring.result(now.Add(5*time.Second), now.Add(7*time.Second))
	if !ok || len(ss) != 0 {
		t.Fatal("an ownerless close recreated an expired socket")
	}
}

func TestWatchRebaseCounters(t *testing.T) {
	var w watchActivity
	start := time.Unix(100, 0)
	id := counterID{id: 5}
	for i := 0; i <= 150; i++ {
		x := watchReading{counters: counterSnapshot{at: start.Add(time.Duration(i) * time.Second), procs: map[counterID]*processCounters{id: {cpu: uint64(min(i, 80) * 10000000), read: int64(i), write: 0}}}}
		w.add(x.counters.at.Add(-time.Minute), x)
	}
	st := &SteamActivity{Logs: 2, NetworkAtS: []float64{1, 89, 101, 149}}
	a := w.snapshot(st).result(start, start.Add(90*time.Second), start.Add(150*time.Second), "steam")
	if len(w.readings) != 61 || len(a.Samples) != 60 || a.Samples[0].AtS != 1 || a.Processes[0].PeakCPU != 0 || a.Processes[0].ReadBytes != 60 || !a.Background {
		t.Fatal("unrelated peak, process totals or samples")
	}
	if len(a.Steam.NetworkAtS) != 2 || a.Steam.NetworkAtS[0] != 11 || len(st.NetworkAtS) != 4 {
		t.Fatal("wrong event times")
	}
}
