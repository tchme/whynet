package rules_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

// labCert is a self-signed certificate (its own root) for the given names.
func labCert(t *testing.T, names ...string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func serveWith(t *testing.T, cert tls.Certificate, h http.HandlerFunc) string {
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// A small page and its icon loaded, but the main script on the very same host froze.
func TestSameHostStall(t *testing.T) {
	cert, pool := labCert(t, "example.com")
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		unfinished bool
		pinned     bool
		bytes      int
		want       string
	}{
		{"stuck script", true, false, 20810, "content_stall"},
		{"stuck script with hosts entry", true, true, 20810, "content_stall"},
		{"retry succeeds", true, true, -1, "page_slow"},
		{"retry disconnected", true, true, -2, "page_slow"},
		{"headers only", true, true, 0, "page_slow"},
		{"past the stall limit", true, true, 64 << 10, "page_slow"},
		{"finished late", false, true, -1, "page_slow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var retries atomic.Int32
			main := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
				switch r.RequestURI {
				case "/":
					fmt.Fprint(w, `<link rel="icon" href="/icon.ico"><script type="module" src="/assets/app.js?v=private"></script>`)
				case "/assets/app.js?v=private":
					retries.Add(1)
					if tc.bytes == -2 {
						panic(http.ErrAbortHandler)
					}
					if tc.bytes < 0 {
						fmt.Fprint(w, "ok")
						return
					}
					w.Header().Set("Content-Length", "591767")
					w.Write(make([]byte, tc.bytes))
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
					}
				default:
					t.Errorf("unexpected request %q", r.RequestURI)
				}
			})
			l := &lab{pool: pool, routes: map[string]string{"10.0.0.1:443": main}}
			env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
			if tc.pinned {
				env.Local = func(context.Context, string, probe.Markers) probe.Local {
					return probe.Local{Facts: map[string]string{"local.net": "ok", "local.hosts_entry": "true"}}
				}
			}
			env.Browser = func(context.Context, string) probe.BrowserResult {
				f := &probe.SlowFile{URL: "https://example.com/assets/app.js", Host: "example.com", Kind: "script", Ms: 19626, Unfinished: tc.unfinished}
				h := &probe.BrowserHost{Host: "example.com", Requests: 4, Types: []string{"document", "script", "image"}}
				if tc.unfinished {
					f.Error = "net::ERR_TIMED_OUT (no answer while whynet watched)"
					h.Failed, h.Errors = 1, map[string]int{f.Error: 1}
				}
				return probe.BrowserResult{Status: "ok", Requests: 4, Failed: h.Failed, Hosts: []*probe.BrowserHost{h}, Slow: []*probe.SlowFile{f}}
			}
			res, err := probe.Run(context.Background(), env, "example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			facts := res.Facts()
			if got := rules.Match(rs, facts); got.ID != tc.want {
				t.Errorf("verdict %s, want %s", got.ID, tc.want)
			}
			if (tc.unfinished && retries.Load() != 1) || (!tc.unfinished && retries.Load() != 0) {
				t.Errorf("unexpected retries: %d", retries.Load())
			}
			if tc.want == "content_stall" && (facts["res.stall_hosts"] != "example.com" || facts["res.failed"] != "1") {
				t.Errorf("missing stall evidence: %v", facts)
			}
			if tc.unfinished {
				wantRetry := map[int]string{-2: "failed", -1: "complete", 0: "failed", 20810: "stall", 64 << 10: "partial"}[tc.bytes]
				if facts["res.startup_script"] != "true" || facts["res.retry"] != wantRetry || facts["res.retry_file"] != "example.com/assets/app.js" {
					t.Errorf("retry = %v, want %s", facts, wantRetry)
				}
			} else if facts["res.retry"] != "" {
				t.Fatal("retried a finished file")
			}
			data, err := json.Marshal(res)
			if err != nil || strings.Contains(string(data), "v=private") {
				t.Fatalf("sample query leaked or invalid JSON: %v", err)
			}
		})
	}
}

// A 403 to the direct request says nothing about how far the browser got.
func TestBrowserAccessChallenge(t *testing.T) {
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	cert, pool := labCert(t, "example.com")
	var requests atomic.Int32
	page := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Cf-Mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<html><body>private-challenge-data</body></html>")
	})
	l := lab{pool: pool, routes: map[string]string{"10.0.0.1:443": page}}
	for _, tc := range []struct {
		name, title, want string
		script            bool
	}{
		{"waiting for access", "Just a moment", "bot_check", false},
		{"explicit warning", "Выключите VPN", "site_blocks_you", false},
		{"script forbidden", "Example", "browser_script_denied", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
			env.Timeout = time.Second
			env.BrowserAlways = true
			env.Browser = func(context.Context, string) probe.BrowserResult {
				b := probe.BrowserResult{Status: "ok", Visible: true, MainResponse: true, Requests: 1, Title: tc.title}
				if tc.script {
					b.Requests++
					b.Slow = []*probe.SlowFile{{Host: "example.com", URL: "https://example.com/startup.js", Kind: "script", Error: "HTTP 403"}}
				}
				b.Hosts = []*probe.BrowserHost{{Host: "example.com", Requests: b.Requests}}
				return b
			}
			before := requests.Load()
			res, err := probe.Run(t.Context(), env, "example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			f := res.Facts()
			if f["http.status"] != "403" || f["http.challenge"] != "true" || f["br.visible"] != "true" {
				t.Fatalf("missing observations: %v", f)
			}
			if got := rules.Match(rs, f).ID; got != tc.want {
				t.Errorf("got %s, want %s: %v", got, tc.want, f)
			}
			if tc.script && (f["br.worst"] != "http_403" || f["br.problem"] != "true" || f["br.late"] == "true" || f["br.failed"] != "0" || f["res.retry"] != "") {
				t.Errorf("script response lost or counted as a delay: %v", f)
			}
			if got := requests.Load() - before; got != 1 {
				t.Errorf("got %d requests, want the direct check only", got)
			}
			if data, err := json.Marshal(res); err != nil || strings.Contains(string(data), "private-challenge-data") {
				t.Errorf("invalid evidence or retained page body: %v", err)
			}
		})
	}
}

func TestBlankPageWithScript(t *testing.T) {
	cert, pool := labCert(t, "example.com")
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	var retried atomic.Int32
	main := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/":
			fmt.Fprint(w, `<html><body><script type="module" src="/boot.js?v=private"></script></body></html>`)
		case "/boot.js?v=private":
			retried.Add(1)
			fmt.Fprint(w, "ready()")
		default:
			t.Errorf("unexpected request %q", r.RequestURI)
		}
	})
	l := &lab{pool: pool, routes: map[string]string{"10.0.0.1:443": main}}
	for _, tc := range []struct {
		name          string
		script, blank bool
		want          string
	}{
		{"empty page", false, true, "page_blank"},
		{"script behind ten missing images", true, true, "page_script"},
		{"nonempty page", false, false, "all_ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
			env.Browser = func(context.Context, string) probe.BrowserResult {
				r := probe.BrowserResult{Status: "ok", MainResponse: true, Blank: tc.blank, DomMs: 180, LoadMs: 410, Requests: 1, Hosts: []*probe.BrowserHost{{Host: "example.com", Requests: 1}}}
				if tc.script {
					r.LoadMs = 0
					for i := range 10 {
						r.Slow = append(r.Slow, &probe.SlowFile{Host: "example.com", Kind: "image", URL: fmt.Sprintf("https://example.com/%d.jpg", i), Error: "net::ERR_FAILED"})
					}
					r.Slow = append(r.Slow, &probe.SlowFile{Host: "example.com", Kind: "script", URL: "https://example.com/boot.js", Ms: 9000, Unfinished: true})
				}
				return r
			}
			res, err := probe.Run(context.Background(), env, "example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			f := res.Facts()
			if got := rules.Match(rs, f); got.ID != tc.want {
				t.Errorf("%s want %s: %v", got.ID, tc.want, f)
			}
			if tc.script && (f["res.retry"] != "complete" || f["res.retry_file"] != "example.com/boot.js") {
				t.Errorf("script retry: %v", f)
			}
			if b, err := json.Marshal(res); err != nil || strings.Contains(string(b), "v=private") {
				t.Error("private sample query in evidence")
			}
		})
	}
	if retried.Load() != 1 {
		t.Errorf("retried %d times", retried.Load())
	}
}

func TestWorkingHostsEntry(t *testing.T) {
	cert, pool := labCert(t, "example.com")
	main := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script src="/app.js"></script>`)
	})
	l := &lab{pool: pool, routes: map[string]string{"10.0.0.1:443": main, "10.0.0.2:443": main}}
	env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.2"}, nil)
	env.Local = func(context.Context, string, probe.Markers) probe.Local {
		return probe.Local{Facts: map[string]string{"local.net": "ok", "local.hosts_entry": "true"}}
	}
	env.Browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", MainResponse: true, DomMs: 500, LoadMs: 600, Requests: 8,
			Hosts: []*probe.BrowserHost{{Host: "example.com", Requests: 8}}}
	}
	res, err := probe.Run(context.Background(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	f := res.Facts()
	if f["local.hosts_entry"] != "true" || f["dns.match"] != "differ" || f["tls.alt"] != "ok" ||
		f["res.checked"] != "0" || rules.Match(rs, f).ID != "all_ok" || res.Steps[0].Status != "ok" {
		t.Fatalf("working override: %v, facts %v", rules.Match(rs, f), f)
	}
}

// The page opens; what it loads is blocked by name, frozen after 16 KB, or fine.
func TestContentLab(t *testing.T) {
	cert, pool := labCert(t, "example.com", "*.example.com")
	page := func(html string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, html) }
	}
	ok := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "console.log(1)") })
	frozen := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "200000")
		w.Write([]byte(strings.Repeat("a", 16<<10)))
		w.(http.Flusher).Flush()
		select { // then nothing, like the "freezes after ~16 KB" block
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	dpi := dpiServer(t, cert, "img.example.com", false)

	var browser func(context.Context, string) probe.BrowserResult // nil: no browser step
	run := func(html string) (map[string]string, rules.Verdict) {
		main := serveWith(t, cert, page(html))
		l := &lab{pool: pool, routes: map[string]string{
			"10.0.0.1:443": main, "10.0.0.2:443": dpi, "10.0.0.7:443": ok, "10.0.0.8:443": frozen,
		}}
		env := l.env(nil, nil, nil, nil)
		env.Browser = browser
		if browser != nil {
			// These cases test recorded browser timings. Give the local TLS
			// server room to run under -race, leaving the stall cases alone.
			env.Timeout = time.Second
		}
		dns := map[string]string{"example.com": "10.0.0.1", "img.example.com": "10.0.0.2", "cdn.example.com": "10.0.0.7", "slow.example.com": "10.0.0.8"}
		env.Lookup = func(_ context.Context, host string) ([]string, error) {
			if ip, ok := dns[host]; ok {
				return []string{ip}, nil
			}
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		env.DoH = func(_ context.Context, host string) (probe.DoHAnswer, error) {
			if ip, ok := dns[host]; ok {
				return probe.DoHAnswer{Server: "lab", IPs: []string{ip}}, nil
			}
			return probe.DoHAnswer{Server: "lab"}, probe.ErrNXDomain
		}
		res, err := probe.Run(context.Background(), env, "example.com", nil)
		if err != nil {
			t.Fatal(err)
		}
		rs, _, _ := rules.Load()
		f := res.Facts()
		return f, rules.Match(rs, f)
	}

	f, v := run(`<img src="https://img.example.com/a.png" srcset="https://img.example.com/b.png 2x">
		<script src="//cdn.example.com/app.js"></script>
		<link rel="stylesheet" href="https://slow.example.com/s.css">`)
	if v.ID != "content_stall" || f["res.checked"] != "3" || f["res.failed"] != "2" || f["res.worst"] != "sni" || f["res.stall_hosts"] != "slow.example.com" {
		t.Errorf("blocked + frozen: verdict %s, facts %v", v.ID, f)
	}

	f, v = run(`<img src="https://img.example.com/a.png"><script src="https://cdn.example.com/app.js"></script>`)
	if v.ID != "content_blocked" || f["res.failed_hosts"] != "img.example.com" {
		t.Errorf("blocked by name: verdict %s, facts %v", v.ID, f)
	}

	f, v = run(`<script src="https://cdn.example.com/app.js"></script>`)
	if v.ID != "http_reached" || f["res.checked"] != "1" || f["res.failed"] != "0" {
		t.Errorf("HTTPS and static resource reachable without a browser: verdict %s, facts %v", v.ID, f)
	}

	// The browser's only failure is a name no DNS knows: a dead link in the page, not a problem
	// (youtube.com named a googlevideo node that doesn't exist; it was "content_flaky", live).
	browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", DomMs: 500, LoadMs: 600, Requests: 3, Failed: 1, Hosts: []*probe.BrowserHost{
			{Host: "dead.example.com", Requests: 1, Failed: 1, Errors: map[string]int{"net::ERR_NAME_NOT_RESOLVED": 1}, Types: []string{"fetch"}},
			{Host: "cdn.example.com", Requests: 2, Types: []string{"script"}},
		}}
	}
	f, v = run(`<script src="https://cdn.example.com/app.js"></script>`)
	if v.ID != "all_ok" || f["res.browser_dead"] != "true" || f["br.worst"] != "dns" {
		t.Errorf("dead link: verdict %s, facts %v", v.ID, f)
	}

	// One image of a feed never came while the rest of its server's files did: no longer ignored.
	// A counter that came late doesn't count.
	hung := "net::ERR_TIMED_OUT (no answer while whynet watched)"
	browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", DomMs: 500, LoadMs: 600, Requests: 6, Failed: 1, Hosts: []*probe.BrowserHost{
			{Host: "cdn.example.com", Requests: 5, Failed: 1, Errors: map[string]int{hung: 1}, Types: []string{"image"}},
			{Host: "mc.yandex.ru", Requests: 1, Types: []string{"script"}},
		}, Slow: []*probe.SlowFile{
			{URL: "https://mc.yandex.ru/metrika/tag.js", Host: "mc.yandex.ru", Kind: "script", Ms: 9000, Phase: "wait"},
			{URL: "https://cdn.example.com/feed/1.jpg", Host: "cdn.example.com", Kind: "image", Ms: 8000, Unfinished: true, Phase: "none", Error: hung},
		}}
	}
	f, v = run(`<script src="https://cdn.example.com/app.js"></script>`)
	if v.ID != "content_late" || f["br.late_hosts"] != "cdn.example.com" || f["br.late_file"] != "cdn.example.com/feed/1.jpg" ||
		f["br.late_s"] != "8.0+" || f["br.late_phase"] != "none" || f["br.problem"] != "" || f["res.lossy"] != "" {
		t.Errorf("one stuck image: verdict %s, facts %v", v.ID, f)
	}

	// The same, but the stuck file is one the hidden browser misses on every network (YouTube's
	// search keyboard icon, live 2026-11-17): not late.
	browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", DomMs: 500, LoadMs: 600, Requests: 15, Failed: 1, Hosts: []*probe.BrowserHost{
			{Host: "www.gstatic.com", Requests: 15, Failed: 1, Errors: map[string]int{hung: 1}, Types: []string{"image"}},
		}, Slow: []*probe.SlowFile{
			{URL: "https://www.gstatic.com/inputtools/images/tia.png", Host: "www.gstatic.com", Kind: "image", Ms: 7000, Unfinished: true, Phase: "none", Error: hung},
		}}
	}
	f, v = run(`<script src="https://cdn.example.com/app.js"></script>`)
	if v.ID != "all_ok" || f["br.late"] != "" {
		t.Errorf("a known noisy file: verdict %s, facts %v", v.ID, f)
	}

	// Nexus Mods loaded in 1.1 s, but the consent dialog took 4.6 s.
	browser = func(context.Context, string) probe.BrowserResult {
		const host = "eu-us-apac.consentmanager.net"
		return probe.BrowserResult{Status: "ok", DomMs: 1100, Requests: 2, Hosts: []*probe.BrowserHost{
			{Host: "example.com", Requests: 1}, {Host: host, Requests: 1},
		}, Slow: []*probe.SlowFile{
			{URL: "https://" + host + "/delivery/info/", Host: host, Kind: "script", Ms: 4600, Phase: "wait"},
		}}
	}
	f, v = run(`<html></html>`)
	if v.ID != "all_ok" || f["br.late"] != "" {
		t.Errorf("late consent dialog: verdict %s, facts %v", v.ID, f)
	}
}
