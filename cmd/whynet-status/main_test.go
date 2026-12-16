package main

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"whynet/internal/second"
)

func TestOperatorList(t *testing.T) {
	for _, input := range []string{"", "# comment", "box.local", "127.0.0.1", "https://example.org/", "example.org:443", "example.org/a", "example.org\nexample.org", strings.Repeat(" ", 17000)} {
		if _, err := readList(strings.NewReader(input)); err == nil {
			t.Error("accepted invalid list")
		}
	}
	names, err := readList(strings.NewReader("# List\r\nexample.org\r\nexample.net\n"))
	if err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
	f := collect(names, func(ctx context.Context, h string) second.Observation {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("unbounded check")
		}
		return second.Observation{Host: h}
	})
	if f.Version != second.Version || f.Sites[0].Host != "example.org" || f.Sites[1].Host != "example.net" {
		t.Fatal(f)
	}
}

func TestCheckOnlyApprovedAddresses(t *testing.T) {
	ip := netip.MustParseAddr("1.1.1.1")
	ctx := context.Background()
	calls := 0
	fetch := func(_ context.Context, h string, addr netip.Addr) (int, error) {
		if h != "example.org" || addr != ip {
			t.Fatal(h, addr)
		}
		calls++
		return 302, nil
	}
	var answer []netip.Addr
	lookup := func(_ context.Context, network, name string) ([]netip.Addr, error) {
		if network != "ip4" || name != "example.org." {
			t.Fatal(network, name)
		}
		return answer, nil
	}
	for _, raw := range []string{"0.1.2.3", "127.0.0.1", "::1", "10.0.0.1", "169.254.1.1", "192.168.1.1", "172.16.0.1", "100.64.0.1", "25.1.1.1", "26.0.0.1", "192.0.2.3", "203.0.113.1", "198.18.1.1", "224.0.0.1", "240.1.2.3", "::ffff:127.0.0.1", "fe80::a"} {
		answer = []netip.Addr{ip, netip.MustParseAddr(raw)}
		if got := observe(ctx, "example.org", lookup, fetch); got.Outcome != "skipped" || calls != 0 {
			t.Fatal("mixed DNS result", raw, got)
		}
	}
	answer = nil
	if got := observe(ctx, "example.org", lookup, fetch); got.Outcome != "skipped" || calls != 0 {
		t.Fatal(got)
	}
	answer = []netip.Addr{ip}
	if got := observe(ctx, "example.org", lookup, fetch); got.Code != 302 || got.Outcome != "reply" || calls != 1 {
		t.Fatal(got)
	}
	got := observe(ctx, "example.org", lookup, func(context.Context, string, netip.Addr) (int, error) { return 0, errors.New("private details") })
	if got.Outcome != "no_reply" || got.Code != 0 {
		t.Fatal(got)
	}
}
