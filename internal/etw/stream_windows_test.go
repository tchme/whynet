package etw

import (
	"bufio"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestHelperStartAndDisconnect(t *testing.T) {
	client, helper := net.Pipe()
	helper.Close()
	if _, err := receiveStream(client, bufio.NewReader(client), Handlers{}); err == nil {
		t.Fatal("accepted a helper that never started")
	}
	client, helper = net.Pipe()
	go func() { defer helper.Close(); helper.Write([]byte("ready\n")) }()
	stop, err := receiveStream(client, bufio.NewReader(client), Handlers{})
	if err != nil {
		t.Fatal(err)
	}
	if stop() == nil {
		t.Fatal("missed broken recording stream")
	}
}

// A helper that starts, then sends garbage or a cut-off line, ends the recording with an error and
// calls no handler.
func TestReceiveStreamMalformed(t *testing.T) {
	for name, send := range map[string]string{"garbage": "{\"U\":zzz\xff\x00 not json\n", "half line": "{\"F\":{\"PID\":4,"} {
		client, helper := net.Pipe()
		go func() { defer helper.Close(); helper.Write([]byte("ready\n" + send)) }()
		var calls atomic.Int32
		stop, err := receiveStream(client, bufio.NewReader(client), Handlers{
			Packet: func(Packet) { calls.Add(1) }, Frame: func(Frame) { calls.Add(1) }})
		if err != nil {
			t.Fatal(name, err)
		}
		done := make(chan error, 1)
		go func() { done <- stop() }()
		select {
		case err := <-done:
			if err == nil || calls.Load() != 0 {
				t.Errorf("%s: error %v, %d handler calls", name, err, calls.Load())
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: stop hangs", name)
		}
	}
}
