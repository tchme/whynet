package probe

import "testing"

func TestQUICVerifiedTarget(t *testing.T) {
	const ip, host = "192.0.2.1", "example.com"
	for _, tc := range []struct {
		name, target, addr, sni string
		mismatch                bool
	}{
		{"same IPv4", ip, "192.0.2.1:443", host, false},
		{"canonical forms", "2001:0db8:0::1", "[2001:db8::1]:443", "EXAMPLE.COM.", false},
		{"different IP", ip, "192.0.2.2:443", host, true},
		{"different name", ip, "192.0.2.1:443", "other.test", true},
		{"different port", ip, "192.0.2.1:8443", host, true},
		{"missing port", ip, ip, host, true},
		{"missing name", ip, "192.0.2.1:443", "", true},
		{"missing target", ip, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &prober{host: host, ip: tc.target, quicDone: make(chan QUICTry, 1), quicStop: func() {}}
			ev := map[string]any{"ms": 168}
			if tc.addr != "" {
				ev["addr"], ev["sni"] = tc.addr, tc.sni
			}
			p.quicDone <- QUICTry{Class: "ok", Evidence: ev}
			s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
			p.quic(&s)
			want, status := "ok", "ok"
			mismatch, _ := s.Evidence["target_mismatch"].(bool)
			if tc.mismatch {
				want, status = "error", "skip"
			}
			if s.Facts["quic.status"] != want || s.Status != status ||
				mismatch != tc.mismatch || s.Evidence["handshake"].(map[string]any)["ms"] != 168 {
				t.Errorf("unexpected HTTP/3 result: %+v", s)
			}
		})
	}
}
