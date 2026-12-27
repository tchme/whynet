package probe_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestAppNameEvidenceForBlock(t *testing.T) {
	rs, err := rules.LoadApp()
	if err != nil {
		t.Fatal(err)
	}
	const (
		ip      = "203.0.113.7"
		guess   = "shared.test"
		working = "media.shared.test"
		cut     = "chat.shared.test"
		control = "example.org"
	)
	for _, tc := range []struct {
		test, from, name string
		sni              []string
		closeControl     bool
		result, verdict  string
	}{
		{"wildcard", "cert", guess, nil, false, "open", "app_ok"},
		{"exact SAN", "cert", cut, nil, false, "open", "app_ok"},
		{"DNS cache", "cache", cut, nil, false, "open", "app_ok"},
		{"reverse DNS", "ptr", cut, nil, false, "open", "app_ok"},
		{"guess and closed control", "cache", cut, nil, true, "open", "app_ok"},
		{"actual SNI", "sni", working, []string{working}, false, "ok", "app_ok"},
		{"two names", "sni", working, []string{working, cut}, false, "ok", "app_ok"},
		{"confirmed cut", "sni", cut, []string{cut}, false, "sni", "app_blocked_name"},
		{"closed control", "sni", cut, []string{cut}, true, "closed", "app_blocked_maybe"},
		{"same name as control", "sni", control, []string{control}, false, "open", "app_ok"},
		{"no name", "", "", nil, false, "open", "app_ok"},
	} {
		t.Run(tc.test, func(t *testing.T) {
			t.Parallel()
			pub, key, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"*.shared.test"},
				NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
			if tc.from == "cert" && tc.name == cut {
				leaf.DNSNames = []string{cut, working}
			} else if tc.from == "ptr" || tc.name == "" {
				leaf.DNSNames = nil
			}
			der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, pub, key)
			if err != nil {
				t.Fatal(err)
			}
			var controls atomic.Int32
			cfg := &tls.Config{
				Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
				GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
					switch h.ServerName {
					case control:
						attempt := controls.Add(1)
						if tc.closeControl || tc.name == control && attempt == 1 {
							h.Conn.Close()
						}
					case guess, cut:
						h.Conn.Close()
					}
					return nil, nil
				},
			}
			env := probe.Env{
				Timeout: 2 * time.Second,
				Local:   func(context.Context, string, probe.Markers) probe.Local { return probe.Local{} },
				Dial: func(_ context.Context, network, addr string) (net.Conn, error) {
					if network != "tcp" || addr != ip+":443" {
						t.Errorf("unexpected dial %s %s", network, addr)
					}
					client, server := net.Pipe()
					go func() {
						defer server.Close()
						server.SetDeadline(time.Now().Add(2 * time.Second))
						tls.Server(server, cfg).Handshake()
					}()
					return client, nil
				},
			}
			s := &probe.AppServer{IP: ip, Port: 443, Conns: 1, Open: 1}
			var cache map[string]string
			if tc.from == "ptr" {
				env.PTR = func(context.Context, string) ([]string, error) { return []string{cut + "."}, nil }
			}
			if tc.from == "cache" || tc.from == "sni" {
				cache = map[string]string{ip: cut}
			}
			if tc.from == "sni" {
				s.Name, s.NameFrom, s.SNINames = tc.sni[0], "sni", slices.Clone(tc.sni)
			}
			capture := map[string]string{"sni": "ok", "cache": "dns", "ptr": "failed"}[tc.from]
			rec := probe.AppRecording{Capture: capture, Duration: time.Second, Servers: []*probe.AppServer{s}}
			res := rec.Check(t.Context(), env, "Test.exe", probe.UDPRecording{State: "off"}, cache, nil)
			f := res.Facts()
			got := rules.Match(rs, f)
			t.Logf("%s from %s: %s (%s), control attempts %d, verdict %s %s", s.Name, s.NameFrom, s.Result, s.Detail, controls.Load(), got.ID, got.Confidence)
			if res.Capture != capture || s.Name != tc.name || s.NameFrom != tc.from || !slices.Equal(s.SNINames, tc.sni) || !s.Checked || s.Tries == 0 || s.TLS != "yes" {
				t.Fatalf("lost connection evidence: %+v", s)
			}
			if tc.name != "" && tc.name != working && !strings.HasPrefix(s.Detail, "eof:") {
				t.Errorf("missing TLS close: %q", s.Detail)
			}
			if s.Result != tc.result || got.ID != tc.verdict || (f["app.sni"] == "true") != (tc.result == "sni") {
				t.Errorf("want %s and %s, got %+v, facts %v", tc.result, tc.verdict, got, f)
			}
			if tc.result == "sni" && (controls.Load() != 1 || got.Confidence != "high" || f["app.sni_hosts"] != tc.name) {
				t.Errorf("missing independent confirmation: %+v", got)
			}
			if tc.verdict == "app_ok" && (s.Blocked() || f["app.blocked"] != "") {
				t.Errorf("unsupported block: %v", f)
			}
		})
	}
}
