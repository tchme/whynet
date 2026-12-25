package probe

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/cryptobyte"
	"golang.org/x/sys/windows"
	"whynet/internal/domain"
	"whynet/internal/etw"
)

type nameEvent struct {
	Local, Remote netip.AddrPort
	Name          string
	DNS           bool
}

type NameCapture struct {
	conn net.Conn
	rd   *bufio.Reader
}

func StartNames(exe string) *NameCapture {
	c, rd, err := etw.Elevate("names", 3*time.Minute)
	if err != nil {
		return &NameCapture{}
	}
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if json.NewEncoder(c).Encode(exe) != nil {
		c.Close()
		return &NameCapture{}
	}
	if b, err := rd.ReadByte(); err != nil || b != 1 {
		c.Close()
		return &NameCapture{}
	}
	return &NameCapture{c, rd}
}

func (n *NameCapture) Close() {
	if n.conn != nil {
		n.conn.Close()
	}
}

type nameResult struct {
	Listening bool
	Events    []nameEvent
}

func (n *NameCapture) finish(r *recorder) string {
	if n.conn == nil {
		return "failed"
	}
	defer n.Close()
	n.conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := n.conn.Write([]byte{1}); err != nil {
		return "failed"
	}
	var result nameResult
	if json.NewDecoder(io.LimitReader(n.rd, 512<<10)).Decode(&result) != nil {
		return "failed"
	}
	for _, e := range result.Events {
		r.addName(e)
	}
	if !result.Listening {
		return "dns"
	}
	return "ok"
}

func (r *recorder) addName(e nameEvent) {
	c := r.conns[[2]netip.AddrPort{e.Local, e.Remote}]
	if c == nil || !domain.Site(e.Name) {
		return
	}
	s := c.srv
	if e.DNS {
		if s.Name == "" {
			s.Name, s.NameFrom = e.Name, "cache"
		}
		return
	}
	if len(s.SNINames) >= 16 || slices.Contains(s.SNINames, e.Name) {
		return
	}
	s.SNINames = append(s.SNINames, e.Name)
	s.Name, s.NameFrom = s.SNINames[0], "sni"
}

// NameJob keeps packets inside the short-lived elevated helper. Only selected
// TCP endpoints leave it. The recorder checks both ends again before use.
func NameJob(rw *bufio.ReadWriter) error {
	var exe string
	if json.NewDecoder(io.LimitReader(rw, 2048)).Decode(&exe) != nil || exe == "" {
		return io.ErrUnexpectedEOF
	}
	done := make(chan struct{})
	defer close(done)
	events := make(chan nameEvent, 128)
	result := nameResult{}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		ip, ok := addr.(*net.IPNet)
		if !ok || ip.IP.To4() == nil || ip.IP.IsLoopback() {
			continue
		}
		if listenNames([4]byte(ip.IP.To4()), events, done) {
			result.Listening = true
		}
	}
	pids := programPIDs(exe, nil)
	if err := rw.WriteByte(1); err != nil {
		return err
	}
	if err := rw.Flush(); err != nil {
		return err
	}
	stop := make(chan struct{})
	go func() { rw.ReadByte(); close(stop) }()
	tick := time.NewTicker(appProcsEvery)
	defer tick.Stop()
	seen := map[nameEvent]bool{}
	add := func(e nameEvent) {
		if !seen[e] && len(result.Events) < 1024 {
			seen[e] = true
			result.Events = append(result.Events, e)
		}
	}
	dns := func() {
		rows, _ := tcpTable()
		cache := DNSCacheNames()
		for _, row := range rows {
			if pids[row.PID] && internet(row.Remote.Addr()) {
				if name := cache[row.Remote.Addr().String()]; domain.Site(name) {
					add(nameEvent{row.Local, row.Remote, name, true})
				}
			}
		}
	}
	for {
		select {
		case <-stop:
			dns()
			return json.NewEncoder(rw).Encode(result)
		case <-tick.C:
			pids = programPIDs(exe, nil)
			dns()
		case e := <-events:
			if seen[e] || len(result.Events) >= 1024 {
				continue
			}
			rows, _ := tcpTable()
			for _, row := range rows {
				if row.Local == e.Local && row.Remote == e.Remote && pids[row.PID] {
					add(e)
					break
				}
			}
		}
	}
}

func listenNames(ip [4]byte, out chan<- nameEvent, done <-chan struct{}) bool {
	fd, err := windows.Socket(windows.AF_INET, windows.SOCK_RAW, windows.IPPROTO_IP)
	if err != nil {
		return false
	}
	mode := [4]byte{3} // RCVALL_IPLEVEL, no promiscuous mode
	var n uint32
	const sioRcvAll = 0x98000001
	if windows.Bind(fd, &windows.SockaddrInet4{Addr: ip}) != nil ||
		windows.SetsockoptInt(fd, windows.SOL_SOCKET, windows.SO_RCVTIMEO, 500) != nil ||
		windows.WSAIoctl(fd, sioRcvAll, &mode[0], 4, nil, 0, &n, nil, 0) != nil {
		windows.Closesocket(fd)
		return false
	}
	go func() {
		defer windows.Closesocket(fd)
		buf := make([]byte, 65535)
		for {
			select {
			case <-done:
				return
			default:
			}
			n, _, err := windows.Recvfrom(fd, buf, 0)
			if err == windows.WSAETIMEDOUT {
				continue
			}
			if err != nil {
				return
			}
			if e, ok := helloName(buf[:n], ip); ok {
				select {
				case out <- e:
				default:
				}
			}
		}
	}()
	return true
}

// Read only a complete server_name extension in the first outgoing TCP
// segment. Later extensions (often a large key share) may be fragmented.
func helloName(b []byte, ip [4]byte) (nameEvent, bool) {
	var zero nameEvent
	if len(b) < 40 || b[0]>>4 != 4 || b[9] != 6 || [4]byte(b[12:16]) != ip || binary.BigEndian.Uint16(b[6:])&0x1fff != 0 {
		return zero, false
	}
	h := int(b[0]&15) * 4
	if h < 20 || h+20 > len(b) {
		return zero, false
	}
	tcp := b[h:]
	off := int(tcp[12]>>4) * 4
	if off < 20 || off+43 > len(tcp) {
		return zero, false
	}
	data := tcp[off:]
	if data[0] != 22 || data[1] != 3 || data[5] != 1 {
		return zero, false
	}
	end := min(len(data), 5+int(binary.BigEndian.Uint16(data[3:])), 9+int(binary.BigEndian.Uint32(data[5:])&0xffffff))
	if end < 43 {
		return zero, false
	}
	p := cryptobyte.String(data[43:end])
	var skip, ext, hosts, host cryptobyte.String
	var size, id uint16
	if !p.ReadUint8LengthPrefixed(&skip) || !p.ReadUint16LengthPrefixed(&skip) || !p.ReadUint8LengthPrefixed(&skip) || !p.ReadUint16(&size) {
		return zero, false
	}
	p = p[:min(len(p), int(size))]
	for p.ReadUint16(&id) && p.ReadUint16LengthPrefixed(&ext) {
		if id != 0 {
			continue
		}
		var kind uint8
		if !ext.ReadUint16LengthPrefixed(&hosts) || !hosts.ReadUint8(&kind) || kind != 0 || !hosts.ReadUint16LengthPrefixed(&host) {
			return zero, false
		}
		name := strings.ToLower(string(host))
		remote := netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[16:20])), binary.BigEndian.Uint16(tcp[2:]))
		if !internet(remote.Addr()) || !domain.Site(name) {
			return zero, false
		}
		return nameEvent{netip.AddrPortFrom(netip.AddrFrom4(ip), binary.BigEndian.Uint16(tcp)), remote, name, false}, true
	}
	return zero, false
}
