package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"whynet/internal/domain"
)

const (
	imageRounds = 2
	imageIPs    = 2 // per resolver per round, at most eight simultaneous downloads
	imageLimit  = 16 << 10
)

// ImageDNSRow records two independent resolutions and the image attempts they
// produced. The first row uses the computer's own resolver (empty Server).
type ImageDNSRow struct {
	Name     string          `json:"name,omitempty"`
	Server   string          `json:"server,omitempty"`
	DoH      string          `json:"doh,omitempty"` // authenticated endpoint, empty for system DNS
	Rounds   []ImageDNSRound `json:"rounds"`
	Success  int             `json:"success"`
	Total    int             `json:"total"`
	MedianMs int64           `json:"median_ms,omitempty"`
}

type ImageDNSRound struct {
	DNS   string     `json:"dns"`
	IPs   []string   `json:"ips,omitempty"` // all addresses, including ones beyond the sample limit
	Tries []ImageTry `json:"tries,omitempty"`
}

type ImageTry struct {
	IP       string `json:"ip"`
	Result   string `json:"result"`
	FailedAt string `json:"failed_at,omitempty"` // transport phase, not a diagnosis
	HTTP     int    `json:"http,omitempty"`
	Bytes    int    `json:"bytes,omitempty"`
	Ms       int64  `json:"ms"`
}

func (r ImageDNSRow) Label() string { return r.Name + " (" + r.Server + ")" }
func (r ImageDNSRow) Score() string { return fmt.Sprintf("%d/%d", r.Success, r.Total) }

// Steam appends a timestamp even to images with a version in their path.
// Test only the bare path. Comparing the complete prefix also rejects
// credentials that noQuery removed. Never replay a signature or other query.
func (r *cdpReq) imageGET(clean string) bool {
	if r.method != "GET" || r.responded && r.status != 200 && r.status != 206 {
		return false
	}
	if r.url == clean {
		return true
	}
	stamp, found := strings.CutPrefix(r.url, clean+"?t=")
	return found && len(stamp) == 10 && strings.Trim(stamp, "0123456789") == ""
}

// Only retry a static GET that failed on the network or was slow to answer.
// The browser already removed ads, cancellations and known background noise.
func imageCandidate(f *SlowFile) bool {
	if !f.ImageGET || f.Kind != "image" || !domain.Site(f.Host) || len(f.URL) > 2048 || f.IP != "" && !publicImageIP(f.IP) {
		return false
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() != f.Host ||
		(u.Host != f.Host && u.Host != f.Host+":443") || f.URL != noQuery(f.URL) ||
		strings.ContainsAny(u.Path, "?#;\\") || urlKind(u, "") != "image" {
		return false
	}
	switch chromeErrClass(f.Error) {
	case "timeout", "reset", "dns", "refused", "eof":
		return true
	}
	if f.Error != "" {
		return f.Error == "net::ERR_ADDRESS_UNREACHABLE"
	}
	if f.Unfinished {
		return f.Ms >= int64(hungAfter*1000) || f.Phase == "none" && f.Ms >= int64(lateAfter*1000)
	}
	// A long browser queue or downloading a large body does not justify
	// sending the hostname to additional resolvers. Require measured phases.
	ph := f.Phases
	return ph["dns"]+ph["connect"]+ph["tls"]+ph["wait"] >= int64(lateAfter*1000)
}

// Exclude local, proxy, documentation and reserved ranges even if a public DNS
// server returns them alongside a public address.
var reservedImageIPs = []netip.Prefix{
	cgnat, fakeIPs, netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

func publicImageIP(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, reserved := range reservedImageIPs {
		if reserved.Contains(ip) {
			return false
		}
	}
	return true
}

func (p *prober) imageLookup(ctx context.Context, server string) (round ImageDNSRound) {
	defer func() {
		if recover() != nil {
			round = ImageDNSRound{DNS: "error"}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, min(p.env.Timeout, 1500*time.Millisecond))
	defer cancel()
	var ips []string
	var err error
	if server == "" {
		ips, err = p.env.Lookup(ctx, p.image.Host)
	} else {
		ips, err = p.env.LookupDNS(ctx, server, p.image.Host)
	}
	round.DNS = dnsClass(ips, err)
	if round.DNS != "ok" {
		return round
	}
	for _, ip := range ips {
		if !publicImageIP(ip) {
			return ImageDNSRound{DNS: "non_public"}
		}
		if !slices.Contains(round.IPs, ip) {
			round.IPs = append(round.IPs, ip)
		}
	}
	return round
}

// Each round shares one result per IP. Equal DNS answers must not appear
// different because one of two consecutive downloads happened to time out.
func (p *prober) compareImageDNS() []ImageDNSRow {
	facts := p.res.Facts()
	if !p.pageOK || !domain.Site(p.host) || !publicImageIP(p.ip) ||
		facts["local.proxy"] == "on" || facts["http.challenge"] == "true" || facts["br.status"] != "ok" ||
		facts["br.antibot"] == "true" || facts["br.blocked_page"] == "true" || facts["br.blank"] == "true" ||
		facts["br.loaded"] == "false" || facts["br.visible"] == "true" && facts["br.main_response"] != "true" {
		return nil
	}
	ctx, cancel := context.WithTimeout(p.ctx, 17*time.Second)
	defer cancel()
	rows := append([]ImageDNSRow{{}}, imageResolvers...)
	for n := range imageRounds {
		if ctx.Err() != nil {
			return nil
		}
		current := p.imageLookup(ctx, "")
		if current.DNS == "non_public" || ctx.Err() != nil {
			return nil
		}
		rows[0].Rounds = append(rows[0].Rounds, current)
		var wg sync.WaitGroup
		for i := 1; i < len(rows); i++ {
			wg.Go(func() {
				r := &rows[i]
				r.Rounds = append(r.Rounds, p.imageLookup(ctx, r.Server))
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return nil
		}
		byIP := map[string]*ImageTry{}
		for i := range rows {
			r := &rows[i].Rounds[n]
			for j := range min(imageIPs, len(r.IPs)) {
				ip := r.IPs[(n*imageIPs+j)%len(r.IPs)]
				r.Tries = append(r.Tries, ImageTry{IP: ip})
				if byIP[ip] == nil {
					attempt := new(ImageTry)
					byIP[ip] = attempt
					wg.Go(func() { *attempt = p.imageTry(ctx, ip) })
				}
			}
		}
		wg.Wait()
		if ctx.Err() != nil {
			return nil // a cancelled round must not look like a network failure
		}
		for i := range rows {
			for j, tr := range rows[i].Rounds[n].Tries {
				rows[i].Rounds[n].Tries[j] = *byIP[tr.IP]
			}
		}
	}
	return rows
}

// Pin the connection, keeping the original HTTPS name for Host, SNI and
// certificate verification. No cookies, proxy, redirects or response bodies
// are carried over from the browser. Errors never contain the request URL.
func (p *prober) imageTry(ctx context.Context, ip string) (out ImageTry) {
	start := time.Now()
	out.IP, out.Result = ip, "error"
	defer func() {
		if recover() != nil {
			out.Result = "error"
		}
		out.Ms = time.Since(start).Milliseconds()
	}()
	ctx, cancel := context.WithTimeout(ctx, min(p.env.Timeout, 5*time.Second))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", p.image.URL, nil)
	if err != nil {
		return out
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", imageLimit-1))
	conn, err := p.env.Dial(ctx, "tcp", net.JoinHostPort(ip, "443"))
	if err != nil {
		out.Result, out.FailedAt = netClass(err), "connect"
		return out
	}
	defer conn.Close()
	tr := http.Transport{
		DialContext:     func(context.Context, string, string) (net.Conn, error) { return conn, nil },
		TLSClientConfig: &tls.Config{RootCAs: p.env.RootCAs}, TLSHandshakeTimeout: min(p.env.Timeout, 5*time.Second),
		DisableKeepAlives: true, DisableCompression: true,
	}
	// A reachable TCP port does not mean TLS or the HTTP response succeeded.
	// Hooks may run on the transport's goroutine even during cancellation.
	var handshaking, ready atomic.Bool
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() { handshaking.Store(true) },
		GotConn:           func(httptrace.GotConnInfo) { ready.Store(true) },
	}
	resp, err := tr.RoundTrip(req.WithContext(httptrace.WithClientTrace(ctx, trace)))
	if err != nil {
		out.Result = tlsClass(err)
		switch {
		case ready.Load():
			out.FailedAt = "wait"
		case handshaking.Load():
			out.FailedAt = "tls"
		}
		return out
	}
	defer resp.Body.Close()
	out.HTTP = resp.StatusCode
	if out.HTTP != 200 && out.HTTP != 206 {
		out.Result = "http"
		return out
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, imageLimit))
	out.Bytes = len(b)
	switch {
	case err != nil:
		out.Result, out.FailedAt = netClass(err), "download"
	case !imagePrefix(resp, b):
		out.Result = "not_image"
	default:
		out.Result = "ok"
	}
	return out
}

func imagePrefix(resp *http.Response, b []byte) bool {
	if resp.StatusCode == 206 {
		var last, size int
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes 0-%d/%d", &last, &size); err != nil ||
			len(b) != min(size, imageLimit) || last != len(b)-1 {
			return false
		}
	}
	// A gateway or sign-in page can answer 200 and even claim image/*.
	mediaType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if strings.EqualFold(strings.TrimSpace(mediaType), "image/svg+xml") {
		// Read just the root element. HTML error pages can contain SVG icons.
		decoder := xml.NewDecoder(bytes.NewReader(b))
		for {
			token, err := decoder.Token()
			if err != nil {
				return false
			}
			if root, ok := token.(xml.StartElement); ok {
				return root.Name.Local == "svg"
			}
		}
	}
	return strings.HasPrefix(http.DetectContentType(b), "image/") ||
		len(b) >= 12 && (string(b[4:12]) == "ftypavif" || string(b[4:12]) == "ftypavis")
}

// Count a lookup that gave no usable address as one failed attempt. Measure
// the median successful download time, including connection setup, without DNS.
func (r *ImageDNSRow) measure() {
	r.Total, r.MedianMs = 0, 0
	var times []int64
	for _, round := range r.Rounds {
		r.Total += max(1, len(round.Tries))
		for _, tr := range round.Tries {
			if tr.Result == "ok" {
				times = append(times, tr.Ms)
			}
		}
	}
	r.Success = len(times)
	if r.Success > 0 {
		slices.Sort(times)
		r.MedianMs = (times[(len(times)-1)/2] + times[len(times)/2]) / 2
	}
}

// Count only transport failures, never a site rejecting the request, an
// unverifiable certificate, a non-image response or a local check error.
func (r ImageDNSRound) networkFailure() bool {
	if r.DNS != "ok" {
		return r.DNS == "nxdomain" || r.DNS == "timeout" || r.DNS == "empty"
	}
	failed := 0
	for _, tr := range r.Tries {
		switch tr.Result {
		case "timeout", "reset", "eof", "refused", "unreachable":
			failed++
		case "ok":
		default:
			return false
		}
	}
	return failed > 0 && failed*2 >= len(r.Tries)
}

// Record both sides separately for the rules. Even overlapping untested
// addresses matter: a different order within one pool proves no advantage.
func imageDNSFacts(s *Step, host string, rows []ImageDNSRow) {
	for i := range rows {
		rows[i].measure()
	}
	s.Evidence["image_dns"] = rows
	s.Facts["res.image_host"] = host
	s.Facts["res.image_system"] = rows[0].Score()
	repeated := len(rows[0].Rounds) == imageRounds
	var system []string
	for _, r := range rows[0].Rounds {
		repeated = repeated && r.networkFailure()
		system = append(system, r.IPs...)
	}
	if repeated {
		s.Facts["res.image_fail_both"] = "true"
		s.Status = "warn"
		// In both rounds all non-successes were network failures. Keep
		// distinct addresses only when each behaved consistently.
		var ok, failed string
		for _, tr := range rows[0].Rounds[0].Tries {
			if slices.ContainsFunc(rows[0].Rounds[1].Tries, func(other ImageTry) bool {
				return tr.IP == other.IP && (tr.Result == "ok") == (other.Result == "ok")
			}) {
				if tr.Result == "ok" {
					ok = tr.IP
				} else {
					failed = tr.IP
				}
			}
		}
		if ok != "" && failed != "" && ok != failed {
			s.Facts["res.image_ok_ip"] = ok
			s.Facts["res.image_failed_ip"] = failed
		}
	}
	var best *ImageDNSRow
	for i := 1; i < len(rows); i++ {
		r := &rows[i]
		if len(r.Rounds) != imageRounds || r.Success < imageRounds || r.Success != r.Total ||
			slices.ContainsFunc(r.Rounds, func(rd ImageDNSRound) bool { return overlap(system, rd.IPs) }) {
			continue
		}
		if best == nil || r.MedianMs < best.MedianMs {
			best = r
		}
	}
	if best != nil {
		s.Facts["res.image_alt_clean"] = "true"
		s.Facts["res.image_alt"] = best.Label()
		s.Facts["res.image_alt_score"] = best.Score()
	}
}
