package etw

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestReceiveOnlyNetworkEvents(t *testing.T) {
	var got []Traffic
	var packets int
	h := Handlers{Receive: func(r Traffic) { got = append(got, r) }}
	if jobs(h) != "receive" {
		t.Fatal("mixed jobs", jobs(h))
	}
	h.Packet = func(Packet) { packets++ }
	handlerMu.Lock()
	old := handler
	handler = h
	handlerMu.Unlock()
	defer func() { handlerMu.Lock(); handler = old; handlerMu.Unlock() }()
	emit := func(id uint16, b []byte) {
		onPacket(&eventRecord{ID: id, TimeStamp: 116444736000000000 + 1230000, UserData: &b[0], UserDataLength: uint16(len(b))})
	}
	v4 := []byte{47, 0, 0, 0, 22, 1, 0, 0, 192, 168, 0, 4, 8, 8, 8, 8, 0, 12, 1, 187}
	v6 := make([]byte, 44)
	copy(v6, v4[:8])
	v6[8], v6[24], v6[25] = 0x20, 0x20, 0x01
	for _, id := range []uint16{evTCPRecv4, evUDPRecv4, evUDPSend4, 10} {
		emit(id, v4)
	}
	for _, id := range []uint16{evTCPRecv6, evUDPRecv6, evUDPSend6, 26} {
		emit(id, v6)
	}
	emit(evTCPRecv4, v4[:10])
	v4[12] = 127
	emit(evTCPRecv4, v4)
	if len(got) != 4 || packets != 4 {
		t.Fatalf("inbound %d UDP %d", len(got), packets)
	}
	totals := make(receiveTotals)
	for _, r := range got {
		if r.PID != 47 || r.Bytes != 278 || r.Time.UnixMilli() != 123 {
			t.Fatal(r)
		}
		totals.add(r)
	}
	if len(totals) != 1 || totals[receiveBucket{time.UnixMilli(100), 47}] != 1112 {
		t.Fatal(totals)
	}
	for i := range 5000 {
		totals.add(Traffic{Time: time.Unix(1, 0), PID: uint32(i + 1), Bytes: 1})
	}
	if len(totals) > 4097 || totals[receiveBucket{}] != -1 {
		t.Fatal("unbounded receiver or silent data loss")
	}
}

func TestReceiveStreamOnlyTotals(t *testing.T) {
	client, helper := net.Pipe()
	defer helper.Close()
	traffic := Traffic{Time: time.Unix(4, 0), PID: 3, Bytes: 14000}
	payload, _ := json.Marshal(line{R: &traffic})
	if strings.Contains(string(payload), "Remote") || strings.Contains(string(payload), "Local") {
		t.Fatal("unexpected endpoints")
	}
	go func() { helper.Write(append(append([]byte("ready\n"), payload...), '\n')) }()
	recv := make(chan Traffic, 1)
	stop, err := receiveStream(client, bufio.NewReader(client), Handlers{Receive: func(r Traffic) { recv <- r }})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case r := <-recv:
		if r.PID != traffic.PID || r.Bytes != traffic.Bytes || !r.Time.Equal(traffic.Time) {
			t.Fatal(r)
		}
	case <-time.After(time.Second):
		t.Fatal("no totals")
	}
}

func TestDuplexCountersKeepDirectionAndExcludeLoopback(t *testing.T) {
	var sent, received []Traffic
	h := Handlers{Receive: func(v Traffic) { received = append(received, v) }, Send: func(v Traffic) { sent = append(sent, v) }}
	if jobs(h) != "receive,send" {
		t.Fatal(jobs(h))
	}
	handlerMu.Lock()
	old := handler
	handler = h
	handlerMu.Unlock()
	defer func() { handlerMu.Lock(); handler = old; handlerMu.Unlock() }()
	for _, id := range []uint16{10, 11, 26, 27, 42, 43, 58, 59} {
		n := 4
		if id == 26 || id == 27 || id >= 58 {
			n = 16
		}
		data := make([]byte, 8+n*2+4)
		data[0], data[4] = 99, byte(id)
		data[8], data[8+n] = 8, 9
		emit := func() {
			onPacket(&eventRecord{ID: id, TimeStamp: 116444736000000000 + 1230000, UserData: &data[0], UserDataLength: uint16(len(data))})
		}
		emit()
		if n == 4 {
			data[8], data[8+n] = 127, 127
		} else {
			data[8], data[8+n] = 0, 0
		}
		emit()
	}
	if len(sent) != 4 || len(received) != 4 {
		t.Fatal(sent, received)
	}
	for i, x := range sent {
		if x.Bytes%2 != 0 || received[i].Bytes != x.Bytes+1 {
			t.Fatal(sent, received)
		}
	}
}
