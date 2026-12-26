package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"whynet/internal/domain"
)

type transferSample struct {
	target, host string
}
type transferCheck struct {
	hosts              []string
	failures, timeouts int
	sample             transferSample
}

func transferFailure(failure string) bool {
	return strings.HasPrefix(failure, "net::ERR_QUIC_") || failure == "net::ERR_HTTP3_PROTOCOL_ERROR" || failure == "NS_ERROR_NET_HTTP3_PROTOCOL_ERROR"
}

func (c *transferCheck) observe(host, raw, ip, failure string, get bool) {
	if !transferFailure(failure) {
		return
	}
	c.failures++
	if strings.Contains(failure, "QUIC_TOO_MANY_RTOS") {
		c.timeouts++
	}
	c.hosts = appendNew(c.hosts, host)
	if !get || c.sample.target != "" || !domain.Site(host) || len(raw) > 2048 || ip != "" && !publicImageIP(ip) {
		return
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != host && u.Host != host+":443") || raw != noQuery(raw) || strings.ContainsAny(u.Path, "?#;\\") {
		return
	}
	switch urlKind(u, "") {
	case "image", "script", "stylesheet", "font":
		c.sample = transferSample{raw, host}
	}
}

func (c *transferCheck) record(s *Step) {
	if c.failures == 0 {
		return
	}
	s.Status = "warn"
	s.Facts["transfer.hosts"] = shortList(c.hosts)
	s.Facts["transfer.errors"] = strconv.Itoa(c.failures)
	s.Facts["transfer.rtos"] = strconv.Itoa(c.timeouts)
	s.Facts["transfer.quic"] = "true"
}

type transferResult struct {
	Status string `json:"status"`
	Ms     int64  `json:"ms"`
	Bytes  int64  `json:"bytes"`
	HTTP   int    `json:"http,omitempty"`
}

func measureTransfer(ctx context.Context, tr http.RoundTripper, target string, major int) (out transferResult) {
	start := time.Now()
	defer func() { out.Ms = time.Since(start).Milliseconds() }()
	out.Status = "error"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := tr.RoundTrip(req)
	if err == nil {
		defer resp.Body.Close()
		out.HTTP = resp.StatusCode
		if resp.ProtoMajor != major {
			out.Status = "protocol"
			return
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			out.Status = "http"
			return
		}
		out.Bytes, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		if err == nil && out.Bytes > 0 {
			out.Status = "ok"
			return
		}
	}
	var ne net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		out.Status = "timeout"
	}
	return
}

// Use one public address, fresh connections, no redirects or browser credentials.
func compareTransfer(ctx context.Context, env Env, sample transferSample, s *Step) {
	if ctx == nil || sample.target == "" || env.Lookup == nil || env.Dial == nil || env.Timeout <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, env.Timeout)
	defer cancel()
	ips, err := env.Lookup(ctx, sample.host)
	if err != nil || len(ips) == 0 || !publicImageIP(ips[0]) {
		return
	}
	runTransferPair(ctx, env, sample, s, net.JoinHostPort(ips[0], "443"))
}

func runTransferPair(ctx context.Context, env Env, sample transferSample, s *Step, addr string) {
	cfg := &tls.Config{ServerName: sample.host, RootCAs: env.RootCAs}
	h3 := &http3.Transport{TLSClientConfig: cfg.Clone(), Dial: func(ctx context.Context, _ string, t *tls.Config, q *quic.Config) (*quic.Conn, error) {
		return quic.DialAddr(ctx, addr, t, q)
	}}
	defer h3.Close()
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	h2 := &http.Transport{Protocols: protocols, TLSClientConfig: cfg, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return env.Dial(ctx, "tcp", addr)
	}}
	defer h2.CloseIdleConnections()
	ch := make(chan transferResult, 1)
	go func() { ch <- measureTransfer(ctx, h3, sample.target, 3) }()
	tcp := measureTransfer(ctx, h2, sample.target, 2)
	udp := <-ch
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	s.Evidence["transfer_url"] = sample.target
	s.Facts["transfer.host"] = sample.host
	for key, r := range map[string]transferResult{"h2": tcp, "h3": udp} {
		s.Evidence[key] = r
		s.Facts["transfer."+key] = r.Status
		s.Facts["transfer."+key+"_ms"] = strconv.FormatInt(r.Ms, 10)
	}
}

// CompareOwnTransfer runs only for an imported recording with QUIC failures.
func CompareOwnTransfer(ctx context.Context, env Env, rec *OwnRecord, s *Step) {
	compareTransfer(ctx, env, rec.transfer.sample, s)
}
