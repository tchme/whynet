package rules_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/quic"

	"whynet/internal/probe"
	"whynet/rules"
)

// The HTTP/3 step against real QUIC servers on loopback: its facts, its step status, and the verdict.
func TestQUICLab(t *testing.T) {
	alt := func(w http.ResponseWriter) { w.Header().Set("Alt-Svc", `h3=":443"; ma=86400`) }
	offers := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { alt(w) }))
	plain := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	// the offer is on the first answer only, and that one is a redirect inside the same site
	firstOnly := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			alt(w)
			http.Redirect(w, r, "/next", http.StatusFound)
		}
	}))
	// the offer belongs to another site the page redirects to
	otherCert, _ := labCert(t, "other.test")
	elsewhere := serveWith(t, otherCert, func(w http.ResponseWriter, r *http.Request) { alt(w) })
	toElsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://other.test/", http.StatusFound)
	}))
	foreign, _ := labCert(t, "other.example.net")
	pool := x509.NewCertPool()
	for _, s := range []*httptest.Server{offers, plain, firstOnly, toElsewhere} {
		t.Cleanup(s.Close)
		pool.AddCert(s.Certificate())
	}
	pool.AddCert(foreign.Leaf)
	pool.AddCert(otherCert.Leaf)
	cert := offers.TLS.Certificates[0] // valid for example.com
	cut := dpiServer(t, cert, "example.com", false)
	h3 := h3Server(t, cert)

	l := &lab{pool: pool, routes: map[string]string{
		"10.0.0.1:443": offers.Listener.Addr().String(), "udp 10.0.0.1:443": h3, // offered and answers
		"10.0.0.2:443": offers.Listener.Addr().String(), // offered, UDP silent
		"10.0.0.3:443": plain.Listener.Addr().String(),  // not offered, UDP silent
		"10.0.0.4:443": cut, "udp 10.0.0.4:443": quicCut(t), // TCP cut, QUIC cut but alive
		"10.0.0.5:443": cut, // TCP cut, UDP silent
		"10.0.0.6:443": cut, "udp 10.0.0.6:443": h3Server(t, foreign), // another site's certificate
		"10.0.0.7:443": cut, "udp 10.0.0.7:443": quicServer(t, cert, "other-protocol"), // refuses h3
		"10.0.0.8:443": firstOnly.Listener.Addr().String(),
		"10.0.0.9:443": toElsewhere.Listener.Addr().String(), "other.test:443": elsewhere,
	}}
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, ip string
		facts    map[string]string
		step     string // the quic step's status
		verdict  string
	}{
		{"offered, answers", "10.0.0.1", map[string]string{"quic.status": "ok", "quic.offered": "true"}, "ok", "http_reached"},
		{"offered, UDP silent", "10.0.0.2", map[string]string{"quic.status": "silent", "quic.offered": "true", "quic.port": "silent"}, "warn", "http_reached"},
		{"not offered, UDP silent", "10.0.0.3", map[string]string{"quic.status": "skip", "quic.offered": "false"}, "skip", "http_reached"},
		{"TCP cut, the QUIC server alive but cut", "10.0.0.4", map[string]string{"quic.status": "silent", "quic.port": "open"}, "warn", "sni_blocked"},
		{"TCP cut, UDP silent", "10.0.0.5", map[string]string{"quic.status": "unknown", "quic.port": "silent"}, "skip", "sni_blocked"},
		{"TCP cut, another site's certificate", "10.0.0.6", map[string]string{"quic.status": "cert_name"}, "skip", "sni_blocked"},
		{"TCP cut, no h3 on the server", "10.0.0.7", map[string]string{"quic.status": "closed"}, "skip", "sni_blocked"},
		{"the offer on the first redirect of the site", "10.0.0.8", map[string]string{"quic.offered": "true"}, "", "http_reached"},
		{"the offer of another site does not count", "10.0.0.9", map[string]string{"quic.offered": "false"}, "", "http_reached"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := probe.Run(context.Background(), l.env([]string{c.ip}, nil, []string{c.ip}, nil), "example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			f := res.Facts()
			for k, want := range c.facts {
				if f[k] != want {
					t.Errorf("%s = %q, want %q; facts %v", k, f[k], want, f)
				}
			}
			var step probe.Step
			for _, s := range res.Steps {
				if s.ID == "quic" {
					step = s
				}
			}
			if c.step != "" && step.Status != c.step {
				t.Errorf("step status %q, want %q: %+v", step.Status, c.step, step)
			}
			if c.name == "not offered, UDP silent" && step.Ms >= 100 {
				t.Errorf("the step waited %d ms for an answer nobody needs", step.Ms)
			}
			if got := rules.Match(rs, f); got.ID != c.verdict {
				t.Errorf("verdict %s, want %s", got.ID, c.verdict)
			}
		})
	}
}

func h3Server(t *testing.T, cert tls.Certificate) string { return quicServer(t, cert, "h3") }

// quicServer is a QUIC server on loopback that speaks only the given ALPN.
func quicServer(t *testing.T, cert tls.Certificate, alpn string) string {
	ep, err := quic.Listen("udp", "127.0.0.1:0", &quic.Config{TLSConfig: &tls.Config{
		Certificates: []tls.Certificate{cert}, NextProtos: []string{alpn}, MinVersion: tls.VersionTLS13}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		ep.Close(ctx)
	})
	return ep.LocalAddr().String()
}

// quicCut answers the version question like a QUIC server and drops every real hello.
func quicCut(t *testing.T) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if n >= 1200 && string(b[1:5]) != "\x00\x00\x00\x01" {
				c.WriteTo([]byte{0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}, from)
			}
		}
	}()
	return c.LocalAddr().String()
}
