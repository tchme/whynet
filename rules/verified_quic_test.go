package rules_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestVerifiedQUICContradictsDNSSpoof(t *testing.T) {
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	const host, system, alt = "example.com", "192.0.2.1", "192.0.2.2"
	cert, pool := labCert(t, host)
	foreign, _ := labCert(t, "other.test")
	pool.AddCert(foreign.Leaf)
	h3 := h3Server(t, cert)
	l := lab{pool: pool, routes: map[string]string{
		"192.0.2.9:443":       "refused", // TCP selects the next system address.
		system + ":443":       dpiServer(t, cert, host, false),
		system + ":80":        "refused",
		alt + ":443":          serveWith(t, cert, func(http.ResponseWriter, *http.Request) {}),
		"udp " + alt + ":443": h3,
	}}
	for _, tc := range []struct {
		name, server, status, verdict string
		useAlt                        bool
	}{
		{"verified site", h3, "ok", "tcp_cut_h3_ok", false},
		{"foreign certificate", h3Server(t, foreign), "cert_name", "dns_spoofed", false},
		{"answer for the alternative IP", h3, "error", "dns_spoofed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l.routes["udp "+system+":443"] = tc.server
			env := l.env([]string{"192.0.2.9", system}, nil, []string{alt}, nil)
			env.Timeout = time.Second
			env.QUIC = func(ctx context.Context, ip, name string) probe.QUICTry {
				if tc.useAlt {
					ip = alt // A valid handshake for another address cannot verify this one.
				}
				return probe.QUICAttempt(ctx, env, ip+":443", name)
			}
			res, err := probe.Run(t.Context(), env, host, nil)
			if err != nil {
				t.Fatal(err)
			}
			f := res.Facts()
			if f["dns.match"] != "differ" || f["dns.used"] != "system" || f["tcp.ip"] != system ||
				f["tls.status"] != "reset" || f["tls.alt"] != "ok" || f["quic.status"] != tc.status {
				t.Errorf("unexpected measurements: %v", f)
			}
			if got := rules.Match(rs, f); got.ID != tc.verdict {
				t.Errorf("got %+v, want %s", got, tc.verdict)
			}
			for _, r := range rules.MatchAll(rs, f) {
				if (r.ID == "dns_spoofed" || r.ID == "tcp_cut_h3_ok") && r.ID != tc.verdict {
					t.Errorf("contradictory rule %s also matched", r.ID)
				}
			}
		})
	}
}
