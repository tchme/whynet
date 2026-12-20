package probe

import (
	"net"
	"testing"
)

func TestDNSAddressUsesIPv6InterfaceOnlyForLinkLocal(t *testing.T) {
	for _, test := range []struct {
		ip    string
		index uint32
		want  string
	}{
		{"fe80::1", 12, "fe80::1%12"},
		{"fe80::1", 14, "fe80::1%14"},
		{"fe80::1", 0, ""},
		{"2001:db8::1", 12, "2001:db8::1"},
		{"169.254.1.1", 12, "169.254.1.1"},
		{"192.0.2.1", 12, "192.0.2.1"},
	} {
		if got := dnsAddress(net.ParseIP(test.ip), test.index); got != test.want {
			t.Errorf("%s on %d: %q, want %q", test.ip, test.index, got, test.want)
		}
	}
}

func TestAdapterAddressMaskIndependentOfPublicLookup(t *testing.T) {
	for _, observed := range []string{"", "198.51.100.84", "203.0.113.47"} {
		l := Local{Mask: map[string]string{}}
		l.maskAdapters([]Adapter{
			{IPv4: []string{"192.168.10.2", "203.0.113.47", "169.254.10.1"}},
			{IPv4: []string{"100.64.10.1", "192.0.2.120", "127.0.0.1"}},
		})
		if observed != "" {
			l.Mask[observed] = maskIP(observed)
		}
		want := 2
		if observed == "198.51.100.84" {
			want++
		}
		if len(l.Mask) != want || l.Mask["203.0.113.47"] != "203.0.x.x" || l.Mask["192.0.2.120"] != "192.0.x.x" || observed != "" && l.Mask[observed] == "" {
			t.Errorf("public lookup %q: %v", observed, l.Mask)
		}
	}
}
