package live

import (
	"errors"
	"net/netip"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ICMP through iphlpapi: no admin rights needed (ping.exe and tracert.exe use the same calls).
var (
	iphlpapi        = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreate  = iphlpapi.NewProc("IcmpCreateFile")
	procIcmpSend    = iphlpapi.NewProc("IcmpSendEcho")
	procIcmpClose   = iphlpapi.NewProc("IcmpCloseHandle")
	errIcmpHandle   = errors.New("IcmpCreateFile failed")
	echoPayload     = make([]byte, 32) // the size ping.exe sends
	replyBufferSize = 256              // one reply, its echoed data and room for an ICMP error
)

// Windows IP_STATUS codes an echo can end with.
const (
	ipSuccess             = 0
	ipDestNetUnreachable  = 11002
	ipDestHostUnreachable = 11003
	ipDestProtUnreachable = 11004
	ipDestPortUnreachable = 11005
	ipPacketTooBig        = 11009
	ipReqTimedOut         = 11010
	ipTTLExpiredTransit   = 11013
	ipFlagDF              = 0x02
	ipv4EchoHeaders       = 20 + 8
)

// ipOptionInformation is IP_OPTION_INFORMATION (the TTL of the request).
type ipOptionInformation struct {
	TTL         uint8
	Tos         uint8
	Flags       uint8
	OptionsSize uint8
	OptionsData *byte
}

// icmpEchoReply is ICMP_ECHO_REPLY as a 64-bit process gets it.
type icmpEchoReply struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          unsafe.Pointer
	Options       ipOptionInformation
}

// Ping is one echo to ip: its round trip, or false when nothing came back.
func Ping(ip netip.Addr, timeout time.Duration) (time.Duration, bool) {
	r, ok, err := systemEcho(ip, 0, timeout)
	return r.RTT, err == nil && ok && r.Kind == "reply"
}

// systemEcho sends one ICMP echo request to ip with the given TTL (0: the system default) and
// waits up to timeout. ok is false when nobody answered in time.
func systemEcho(ip netip.Addr, ttl int, timeout time.Duration) (r Reply, ok bool, err error) {
	var opts *ipOptionInformation
	if ttl > 0 {
		opts = &ipOptionInformation{TTL: uint8(min(ttl, 255))}
	}
	start := time.Now()
	r, status, _, err := sendEcho(ip, echoPayload, opts, timeout)
	if err != nil {
		return r, false, err
	}
	return echoReply(r, status, time.Since(start), timeout)
}

func echoReply(r Reply, status uint32, elapsed, timeout time.Duration) (Reply, bool, error) {
	// Windows may report a timeout early, with no source address. The
	// monitor counts errors as unknown and a full wait as a missing reply.
	if status == ipReqTimedOut && echoTimeout(elapsed, timeout) == "early" {
		return r, false, errors.New("IcmpSendEcho returned before the timeout window")
	}
	if !r.From.IsValid() {
		return r, false, nil
	}
	switch status {
	case ipSuccess:
		r.Kind = "reply"
	case ipTTLExpiredTransit:
		r.Kind = "ttl"
	case ipDestNetUnreachable, ipDestHostUnreachable, ipDestProtUnreachable, ipDestPortUnreachable:
		r.Kind = "unreachable"
	default:
		return r, false, nil
	}
	return r, true, nil
}

// MeasureEcho reports a response to a packet of the given TOTAL IPv4 size.
// A local error is not a lost packet. Only IP_PACKET_TOO_BIG is explicit
// evidence that fragmentation would be needed.
func MeasureEcho(ip netip.Addr, size int, df bool, wait time.Duration) (time.Duration, string) {
	if size <= ipv4EchoHeaders || size > 1500 || wait < time.Millisecond || wait > 5*time.Second {
		return 0, "unknown"
	}
	var opts *ipOptionInformation
	if df {
		opts = &ipOptionInformation{TTL: 64, Flags: ipFlagDF}
	}
	data := make([]byte, size-ipv4EchoHeaders)
	start := time.Now()
	r, status, n, err := sendEcho(ip, data, opts, wait)
	switch {
	case err != nil:
		return 0, "unknown"
	case status == ipSuccess && r.From == ip && n == len(data):
		return r.RTT, "ok"
	case status == ipReqTimedOut:
		return 0, echoTimeout(time.Since(start), wait)
	case status == ipPacketTooBig:
		return 0, "too_big"
	case status >= ipDestNetUnreachable && status <= ipDestPortUnreachable:
		return 0, "unreachable"
	default:
		return 0, "unknown"
	}
}

// On Windows a timeout can arrive much earlier than the requested window.
// Do not label it as a missing reply when the peer had less than 650 ms.
func echoTimeout(elapsed, wait time.Duration) string {
	if elapsed < min(wait, 650*time.Millisecond) {
		return "early"
	}
	return "timeout"
}

func sendEcho(ip netip.Addr, data []byte, opts *ipOptionInformation, timeout time.Duration) (r Reply, status uint32, echoed int, err error) {
	if !ip.Is4() {
		return r, 0, 0, errors.New("IPv4 only")
	}
	h, _, callErr := procIcmpCreate.Call()
	if windows.Handle(h) == windows.InvalidHandle {
		return r, 0, 0, errors.Join(errIcmpHandle, callErr)
	}
	defer procIcmpClose.Call(h)

	a := ip.As4()
	dest := uint32(a[0]) | uint32(a[1])<<8 | uint32(a[2])<<16 | uint32(a[3])<<24 // IPAddr: network order in memory
	buf := make([]byte, max(replyBufferSize, int(unsafe.Sizeof(icmpEchoReply{}))+len(data)+8))
	start := time.Now()
	n, _, callErr := procIcmpSend.Call(h, uintptr(dest),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)),
		uintptr(unsafe.Pointer(opts)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
		uintptr(timeout.Milliseconds()))
	elapsed := time.Since(start)

	// A router's "TTL expired" may come back as a reply (n = 1) or as the call's error with the
	// reply still filled in; read the reply either way.
	if n == 0 {
		var errno windows.Errno
		if !errors.As(callErr, &errno) || errno == 0 {
			return r, ^uint32(0), 0, nil
		}
		status = uint32(errno)
	}
	rep := (*icmpEchoReply)(unsafe.Pointer(&buf[0]))
	if n > 0 {
		status = rep.Status
	}
	if rep.Address == 0 {
		return r, status, 0, nil
	}
	r.From = netip.AddrFrom4([4]byte{byte(rep.Address), byte(rep.Address >> 8), byte(rep.Address >> 16), byte(rep.Address >> 24)})
	// The API rounds to whole milliseconds; the wall clock keeps the fraction for a sub-ms LAN.
	r.RTT = time.Duration(rep.RoundTripTime) * time.Millisecond
	if rep.RoundTripTime <= 1 && elapsed < 2*time.Millisecond {
		r.RTT = elapsed
	}
	return r, status, int(rep.DataSize), nil
}
