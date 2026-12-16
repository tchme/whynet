// Command whynet-status prepares a static JSON file on a separate machine.
// Only its operator's local list determines which sites are checked.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"whynet/internal/domain"
	"whynet/internal/second"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: whynet-status sites.txt > status.json")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, w io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	names, err := readList(f)
	if err != nil {
		return err
	}
	feed := collect(names, measure)
	return json.NewEncoder(w).Encode(feed)
}

func readList(r io.Reader) ([]string, error) {
	const limit = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("cannot read site list")
	}
	var names []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		if !domain.Site(name) || seen[name] || len(names) >= second.MaxSites {
			return nil, errors.New("expected up to 32 unique public domain names, one per line")
		}
		names = append(names, name)
		seen[name] = true
	}
	if len(names) == 0 {
		return nil, errors.New("no sites configured")
	}
	return names, nil
}

func collect(names []string, check func(context.Context, string) second.Observation) second.Feed {
	feed := second.Feed{Version: second.Version, Sites: make([]second.Observation, len(names))}
	jobs := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, name := range names {
		jobs <- struct{}{}
		wg.Go(func() {
			defer func() { <-jobs }()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			feed.Sites[i] = check(ctx, name)
		})
	}
	wg.Wait()
	return feed
}

// Exclude shared, special-use, test and overlay ranges that pass IsGlobalUnicast.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("25.0.0.0/8"), netip.MustParsePrefix("26.0.0.0/8"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func allowed(addrs []netip.Addr) bool {
	if len(addrs) == 0 {
		return false
	}
	for _, ip := range addrs {
		if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
			return false
		}
		for _, prefix := range reserved {
			if prefix.Contains(ip) {
				return false
			}
		}
	}
	return true
}

func measure(ctx context.Context, host string) second.Observation {
	return observe(ctx, host, net.DefaultResolver.LookupNetIP, head)
}

func observe(ctx context.Context, host string, resolve func(context.Context, string, string) ([]netip.Addr, error), request func(context.Context, string, netip.Addr) (int, error)) second.Observation {
	started := time.Now()
	o := second.Observation{Host: host, At: started.UTC().Truncate(time.Second), Outcome: "skipped"}
	if !domain.Site(host) {
		return o
	}
	// Resolve once. A mixed private/public answer is never used.
	ips, err := resolve(ctx, "ip4", host+".")
	if err != nil || !allowed(ips) {
		return o
	}
	o.Outcome = "no_reply"
	if code, err := request(ctx, host, ips[0]); err == nil && code >= 200 && code <= 599 {
		o.Outcome = "reply"
		o.Code = code
	}
	o.Ms = time.Since(started).Milliseconds()
	return o
}

func head(ctx context.Context, host string, ip netip.Addr) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return 0, err
	}
	// Dial only the checked address. HTTPS still verifies the original server name.
	tr := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), "443"))
		}}
	defer tr.CloseIdleConnections()
	res, err := tr.RoundTrip(req) // one response only, including redirects
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	return res.StatusCode, nil
}
