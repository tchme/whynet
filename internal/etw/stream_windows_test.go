package etw

import (
	"bufio"
	"net"
	"testing"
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
