package probe

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/net/quic"
)

// QUICTry is what one HTTP/3 attempt saw.
type QUICTry struct {
	Class    string         `json:"class"` // ok, closed, cert_*, timeout, error
	Port     string         `json:"port"`  // open, silent; "" unless Class is timeout
	Evidence map[string]any `json:"evidence"`
}

// QUICAttempt is one HTTP/3 (QUIC over UDP) handshake with addr for host. x/net/quic runs goroutines
// of its own, and a panic there ends the process: outside tests it runs only in the child (QUICMain).
func QUICAttempt(ctx context.Context, env Env, addr, host string) QUICTry {
	start := time.Now()
	st, err := quicHandshake(ctx, env.Dial, addr, host, env.RootCAs, env.Timeout*2/3)
	t := QUICTry{Class: tlsClass(err), Evidence: tlsEvidence(host, st, err)}
	t.Evidence["addr"], t.Evidence["ms"] = addr, time.Since(start).Milliseconds()
	switch {
	case t.Class == "timeout":
		t.Port = quicPort(ctx, env.Dial, addr, env.Timeout/6)
	case err != nil && strings.HasPrefix(err.Error(), "peer closed connection"): // the error's type is not exported
		t.Class = "closed"
	}
	return t
}

type dialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

func quicHandshake(ctx context.Context, dial dialFunc, addr, host string, roots *x509.CertPool, limit time.Duration) (*tls.ConnectionState, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	raw, err := dial(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	ep, err := quic.NewEndpoint(connectedUDP{raw}, nil)
	if err != nil {
		raw.Close()
		return nil, err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		ep.Close(ctx) // closes raw too
	}()
	// The socket's own peer, not addr: the package drops datagrams from anyone it did not dial.
	// The context sets the deadline: the package's own one reads as "CONNECTION_REFUSED".
	c, err := ep.Dial(ctx, "udp", raw.RemoteAddr().String(), &quic.Config{HandshakeTimeout: -1, TLSConfig: &tls.Config{
		ServerName: host, RootCAs: roots, NextProtos: []string{"h3"}, MinVersion: tls.VersionTLS13}})
	if err != nil {
		return nil, err
	}
	st := c.ConnectionState()
	return &st, nil
}

// connectedUDP lets a dialled UDP socket serve as the package's PacketConn: it has one peer only.
type connectedUDP struct{ net.Conn }

func (c connectedUDP) ReadFrom(b []byte) (int, net.Addr, error) {
	n, err := c.Read(b)
	return n, c.RemoteAddr(), err
}

func (c connectedUDP) WriteTo(b []byte, _ net.Addr) (int, error) { return c.Write(b) }

// quicPort sends a QUIC packet of a made-up version, with no site name in it. A QUIC server answers
// it with the versions it speaks (RFC 9000, 6), so an answer means UDP gets through to one.
// Silence means nothing: Akamai never answers (measured 2026-12-16).
func quicPort(ctx context.Context, dial dialFunc, addr string, wait time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, 2*wait)
	defer cancel()
	c, err := dial(ctx, "udp", addr)
	if err != nil {
		return "silent"
	}
	defer c.Close()
	pkt := make([]byte, 1200) // the smallest first packet a server may answer
	rand.Read(pkt)
	copy(pkt, []byte{0xc0, 0x1a, 0x2a, 0x3a, 0x4a, 8}) // long header, a reserved version, an 8-byte id
	pkt[14] = 8                                        // the other id
	buf := make([]byte, 1500)
	for range 2 {
		c.Write(pkt)
		c.SetReadDeadline(time.Now().Add(wait))
		n, err := c.Read(buf)
		if err == nil && n >= 7 && buf[0]&0x80 != 0 && string(buf[1:5]) == "\x00\x00\x00\x00" {
			return "open"
		}
	}
	return "silent"
}

// quicTarget checks the child's two arguments: an IP address and a host name, nothing else.
func quicTarget(args []string) (addr, host string, ok bool) {
	if len(args) != 2 {
		return "", "", false
	}
	ip, err := netip.ParseAddr(args[0])
	host, path, terr := Target(args[1])
	if err != nil || ip.Zone() != "" || terr != nil || host != args[1] || path != "/" {
		return "", "", false
	}
	return netip.AddrPortFrom(ip, 443).String(), host, true
}

// startQUIC begins the HTTP/3 attempt in the background while the TCP steps run; the quic step, the
// last one, takes the answer.
func (p *prober) startQUIC() {
	if p.ip == "" || p.env.QUIC == nil {
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	done := make(chan QUICTry, 1)
	p.quicDone, p.quicStop = done, cancel
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- QUICTry{Class: "error", Evidence: map[string]any{"error": fmt.Sprint(r)}}
			}
		}()
		done <- p.env.QUIC(ctx, p.ip, p.host)
	}()
}

// A successful handshake only verifies the selected address and site name.
func (t QUICTry) matchesTarget(ip, host string) bool {
	addr, _ := t.Evidence["addr"].(string)
	sni, _ := t.Evidence["sni"].(string)
	target, ipErr := netip.ParseAddr(ip)
	peer, addrErr := netip.ParseAddrPort(addr)
	return ipErr == nil && addrErr == nil && peer == netip.AddrPortFrom(target, 443) &&
		host != "" && strings.EqualFold(strings.TrimSuffix(sni, "."), host)
}

// quic takes the background attempt's answer.
func (p *prober) quic(s *Step) {
	if p.quicDone == nil {
		s.Facts["quic.status"] = "skip"
		s.Status = "skip"
		return
	}
	defer p.quicStop()
	if p.pageOK || p.h3Offered {
		s.Facts["quic.offered"] = fmt.Sprint(p.h3Offered)
	}
	var t QUICTry
	select {
	case t = <-p.quicDone:
	default:
		if p.pageOK && !p.h3Offered {
			// The site opened and offers no HTTP/3: browsers won't try it, so don't wait for silence.
			s.Facts["quic.status"] = "skip"
			s.Status = "skip"
			return
		}
		select {
		case t = <-p.quicDone:
		case <-time.After(2 * p.env.Timeout): // the attempt ends by itself long before
			t = QUICTry{Class: "error", Evidence: map[string]any{"error": "the attempt did not end"}}
		}
	}
	s.Evidence["handshake"] = t.Evidence
	if t.Port != "" {
		s.Facts["quic.port"] = t.Port
	}
	s.Status = "skip" // nothing to say: no HTTP/3 here, as far as anyone can tell
	switch {
	case t.Class == "ok" && !t.matchesTarget(p.ip, p.host):
		t.Class = "error"
		s.Evidence["target_mismatch"] = true
	case t.Class == "ok":
		s.Status = "ok"
	case t.Class == "timeout" && (t.Port == "open" || p.h3Offered):
		t.Class = "silent"
		// An answer to the version question need not be for this site.
		// If HTTPS worked without an offer, a late timeout is as optional
		// as an attempt still running when we reached this step.
		if !p.pageOK || p.h3Offered {
			s.Status = "warn"
		}
	case t.Class == "timeout":
		t.Class = "unknown"
	}
	s.Facts["quic.status"] = t.Class
}
