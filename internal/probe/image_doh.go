package probe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// Ordinary DNS sent to a different IP can still be answered by the router's
// chosen resolver. Each named alternative must answer for its own HTTPS name.
// Use wire-format DoH for all three: Quad9 has no DNS JSON API.
var imageResolvers = []ImageDNSRow{
	{Name: "Google", Server: "8.8.8.8", DoH: "https://dns.google/dns-query"},
	{Name: "Cloudflare", Server: "1.1.1.1", DoH: "https://cloudflare-dns.com/dns-query"},
	{Name: "Quad9", Server: "9.9.9.9", DoH: "https://dns.quad9.net/dns-query"},
}

func lookupDNS(ctx context.Context, server, host string) ([]string, error) {
	for _, r := range imageResolvers {
		if r.Server != server {
			continue
		}
		tr := &http.Transport{ForceAttemptHTTP2: true, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(server, "443"))
		}}
		defer tr.CloseIdleConnections()
		ips, err := imageDoH(ctx, tr, r.DoH, host)
		if err != nil {
			return nil, &net.DNSError{Name: host, Server: server, Err: err.Error(), IsTimeout: netClass(err) == "timeout", IsNotFound: errors.Is(err, ErrNXDomain)}
		}
		return ips, nil
	}
	return nil, errors.New("unknown image resolver")
}

// RoundTrip never follows a redirect to a different service. The calling
// image lookup limits the entire exchange, including the response body.
func imageDoH(ctx context.Context, tr http.RoundTripper, endpoint, host string) ([]string, error) {
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		return nil, err
	}
	q := dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	msg := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	wire, err := msg.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	const media = "application/dns-message"
	req.Header.Set("Accept", media)
	req.Header.Set("Content-Type", media)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || err != nil || typ != media {
		return nil, fmt.Errorf("invalid DoH response (HTTP %d)", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return nil, err
	}
	var a dnsmessage.Message
	if len(body) >= 1<<16 || a.Unpack(body) != nil || !a.Response || a.Truncated || a.ID != msg.ID || a.OpCode != msg.OpCode ||
		len(a.Questions) != 1 || a.Questions[0].Type != q.Type || a.Questions[0].Class != q.Class ||
		!strings.EqualFold(a.Questions[0].Name.String(), q.Name.String()) {
		return nil, errors.New("invalid DNS reply")
	}
	switch a.RCode {
	case dnsmessage.RCodeSuccess:
	case dnsmessage.RCodeNameError:
		return nil, ErrNXDomain
	default:
		return nil, fmt.Errorf("DNS rcode %d", a.RCode)
	}
	// Only accept A records for the question or its CNAME target. CDNs may
	// return multiple aliases in any order along with unrelated addresses.
	aliases := map[string]string{}
	addresses := map[string][]string{}
	for _, rr := range a.Answers {
		if rr.Header.Class != dnsmessage.ClassINET {
			continue
		}
		key := strings.ToLower(rr.Header.Name.String())
		switch data := rr.Body.(type) {
		case *dnsmessage.CNAMEResource:
			aliases[key] = strings.ToLower(data.CNAME.String())
		case *dnsmessage.AResource:
			addresses[key] = append(addresses[key], netip.AddrFrom4(data.A).String())
		}
	}
	key := strings.ToLower(name.String())
	for range len(aliases) + 1 {
		target, ok := aliases[key]
		if !ok {
			return addresses[key], nil
		}
		key = target
	}
	return nil, errors.New("DNS alias loop")
}
