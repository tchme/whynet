package probe

import (
	"crypto/tls"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestNamesUnavailable(t *testing.T) {
	n := &NameCapture{}
	if n.finish(newRecorder()) != "failed" {
		t.Fatal("missing helper reported success")
	}
	n.Close()
}

func TestAppClientHello(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	defer a.Close()
	b.SetDeadline(time.Now().Add(time.Second))
	go tls.Client(a, &tls.Config{ServerName: "i.scdn.co"}).Handshake()
	packet := make([]byte, 8192)
	n, err := b.Read(packet[40:])
	if err != nil {
		t.Fatal(err)
	}
	packet = packet[:40+n]
	packet[0], packet[9], packet[32] = 0x45, 6, 0x50
	ip := [4]byte{192, 168, 0, 1}
	copy(packet[12:], ip[:])
	copy(packet[16:], []byte{198, 18, 0, 2, 0xaa, 0xab, 1, 187})
	for i := range packet {
		helloName(packet[:i], ip)
	}
	e, ok := helloName(packet, ip)
	if !ok || e.Name != "i.scdn.co" || e.Remote.String() != "198.18.0.2:443" {
		t.Fatal(e)
	}
	if _, ok := helloName(packet, [4]byte{1, 1, 1, 1}); ok {
		t.Fatal("wrong interface")
	}
	r := newRecorder()
	r.add(time.Now(), []tcpRow{{PID: 7, State: tcpEstab, Local: e.Local, Remote: e.Remote}}, map[uint32]bool{7: true})
	s := r.servers[e.Remote]
	r.addName(nameEvent{netip.AddrPort{}, e.Remote, "wrong.com", false})
	if s.Name != "" {
		t.Fatal("unrelated connection")
	}
	r.addName(nameEvent{e.Local, e.Remote, "other.com", true})
	r.addName(e)
	r.addName(e)
	r.addName(nameEvent{e.Local, e.Remote, "pl.scdn.co", false})
	if s.NameFrom != "sni" || s.Name != e.Name || !slices.Equal(s.SNINames, []string{e.Name, "pl.scdn.co"}) {
		t.Fatal(s)
	}
}
