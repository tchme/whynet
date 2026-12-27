package health

import (
	"context"
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"whynet/internal/probe"
)

func TestDNSRepairRequiresPositiveRecheck(t *testing.T) {
	const ip, other = "192.0.2.1", "192.0.2.2"
	action := Action{ID: "dns_source", Value: "dhcp", Adapter: "Wired", Index: 17}
	server := dnsServer{Adapter: action.Adapter, index: action.Index, Server: ip, automatic: true, Ms: 5}
	second, renamed, moved, manual, failed := server, server, server, server, server
	second.Server = other
	renamed.Adapter = "other"
	moved.index++
	manual.Server, manual.Manual, manual.automatic = other, true, false
	failed.Ms, failed.Error = 0, "timeout"
	unknown, unrelated := server, manual
	unknown.automatic = false
	unrelated.index++

	positive := DNSRun{Index: 1, Address: ip, Attempts: []NetAttempt{{State: "ok", MS: 5}}, Replies: 1, Worst: 5}
	negative := DNSRun{Index: 1, Address: ip}
	for range dnsRounds {
		negative.Attempts = append(negative.Attempts, NetAttempt{State: "empty"})
	}
	otherRun, raw, stale := positive, positive, negative
	otherRun.Address, otherRun.Index = other, 2
	raw.Replies = 0
	stale.Replies = 1
	if raw.WithStats().Replies != 1 || raw.Replies != 0 || stale.WithStats().Replies != 0 || stale.Replies != 1 {
		t.Fatal("summary must follow attempts and leave the input unchanged")
	}

	for _, tc := range []struct {
		name    string
		servers []dnsServer
		runs    []DNSRun
		want    bool
	}{
		{"absent", []dnsServer{server}, nil, false},
		{"zero of five", []dnsServer{server}, []DNSRun{negative}, false},
		{"other server", []dnsServer{server}, []DNSRun{negative, otherRun}, false},
		{"other adapter", []dnsServer{renamed}, []DNSRun{positive}, false},
		{"other index", []dnsServer{moved}, []DNSRun{positive}, false},
		{"manual still active", []dnsServer{server, manual}, []DNSRun{positive}, false},
		{"manual elsewhere", []dnsServer{unrelated, server}, []DNSRun{positive}, true},
		{"unknown source", []dnsServer{unknown}, []DNSRun{positive}, false},
		{"settings probe failed", []dnsServer{failed}, []DNSRun{positive}, false},
		{"stale reply counter", []dnsServer{server}, []DNSRun{stale}, false},
		{"counter alone", []dnsServer{server}, []DNSRun{{Address: ip, Replies: 5}}, false},
		{"positive", []dnsServer{server}, []DNSRun{positive}, true},
		{"second automatic", []dnsServer{server, second}, []DNSRun{negative, otherRun}, true},
		{"unaggregated", []dnsServer{server}, []DNSRun{raw}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := netStep("health_dns")
			settings.Evidence["servers"] = tc.servers
			result := &Result{Steps: []probe.Step{*settings}}
			if tc.runs != nil {
				series := netStep("health_dns_series")
				series.Evidence["resolvers"] = tc.runs
				result.Steps = append(result.Steps, *series)
			}
			if got := result.Confirms(action); got != tc.want {
				t.Fatalf("Confirms = %t, want %t", got, tc.want)
			}
		})
	}
}

type dnsReply struct {
	net.Conn
	packet []byte
}

func (d dnsReply) Write(p []byte) (int, error) { return len(p), nil }
func (d dnsReply) Read(p []byte) (int, error)  { return copy(p, d.packet), nil }

func TestDNSRepairRequiresPositiveOffer(t *testing.T) {
	const old, next = "192.0.2.53", "192.0.2.1"
	candidate := dnsFix{Adapter: "Wired", Index: 17, Manual: []string{old}, DHCP: []string{"0.0.0.0", "224.0.0.1", "::ffff:192.0.2.53", next}}
	server := dnsServer{Adapter: "Wired", index: 17, Server: old, Manual: true, Error: "timeout"}
	for _, name := range []string{"positive", "NXDOMAIN", "empty", "wrong name", "cancelled", "manual replied", "manual refused"} {
		t.Run(name, func(t *testing.T) {
			manual := DNSRun{Address: old, Timeouts: dnsRounds}
			for range dnsRounds {
				manual.Attempts = append(manual.Attempts, NetAttempt{State: "timeout"})
			}
			// A stale timeout count must not hide an actual reply from a manual server.
			switch name {
			case "manual replied":
				manual.Attempts[0].State = "ok"
			case "manual refused":
				manual.Attempts[0].State = "refused"
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			lookup := func(qctx context.Context, ip string) string {
				if deadline, ok := qctx.Deadline(); !ok || time.Until(deadline) > dnsQueryWait || ip != next {
					t.Fatal("wrong DHCP probe target or deadline")
				}
				msg := dnsmessage.Message{Header: dnsmessage.Header{ID: 9, Response: true}, Questions: []dnsmessage.Question{dnsQuestion}}
				owner := dnsQuestion.Name
				switch name {
				case "NXDOMAIN":
					msg.RCode = dnsmessage.RCodeNameError
				case "wrong name":
					owner = dnsmessage.MustNewName("example.net.")
				case "cancelled":
					cancel()
				}
				if name != "empty" {
					msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: owner, Class: dnsmessage.ClassINET},
						Body: &dnsmessage.AResource{A: [4]byte{192, 0, 2, 8}}}}
				}
				packet, err := msg.Pack()
				if err != nil {
					t.Fatal(err)
				}
				return queryOnce(dnsReply{packet: packet}, msg.ID)
			}
			s := netStep("health_dns")
			finishDNS(s, []dnsServer{server}, []dnsFix{candidate}, []DNSRun{manual}, func(ip string) bool {
				return dhcpAnswers(ctx, ip, lookup)
			})
			if got := s.Evidence["dns_fix"] != nil; got != (name == "positive") {
				t.Fatalf("offered DHCP = %t", got)
			}
		})
	}
}
