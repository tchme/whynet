package rules_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"whynet/internal/probe"
	"whynet/rules"
)

// The page works, but the system resolver and Google pick the same unreachable
// image edge. A second edge serves HTML and only Quad9's edge serves the picture.
func TestImageDNSLab(t *testing.T) {
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	cert, roots := labCert(t, "shop.example.com", "img.example.com")
	main := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<img src="https://img.example.com/first.jpg">`)
	})
	var attempts, lookups atomic.Int32
	image := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if r.Method != "GET" || r.Host != "img.example.com" || r.TLS.ServerName != r.Host || r.RequestURI != "/failed.png" ||
			r.Header.Get("Range") != "bytes=0-16383" || r.Referer() != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected image request: %s %s %s %v", r.Method, r.Host, r.RequestURI, r.Header)
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Range", "bytes 0-16383/50000")
		w.WriteHeader(206)
		fmt.Fprint(w, "\x89PNG\r\n\x1a\n"+strings.Repeat("x", 16384-8))
	})
	html := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		fmt.Fprint(w, "<html>Access denied</html>")
	})
	l := &lab{pool: roots, routes: map[string]string{
		"11.0.0.1:443": main, "11.0.0.2:443": "refused", "11.0.0.3:443": html, "11.0.0.4:443": image,
	}}
	env := l.env(nil, nil, []string{"11.0.0.1"}, nil)
	env.QUIC = nil
	env.Lookup = func(_ context.Context, host string) ([]string, error) {
		if host == "shop.example.com" {
			return []string{"11.0.0.1"}, nil
		}
		return []string{"11.0.0.2"}, nil
	}
	env.LookupDNS = func(_ context.Context, server, host string) ([]string, error) {
		lookups.Add(1)
		if host != "img.example.com" {
			t.Errorf("unexpected DNS name %q", host)
		}
		return []string{map[string]string{"8.8.8.8": "11.0.0.2", "1.1.1.1": "11.0.0.3", "9.9.9.9": "11.0.0.4"}[server]}, nil
	}
	env.Browser = func(context.Context, string) probe.BrowserResult {
		const timeout = "net::ERR_TIMED_OUT"
		h := &probe.BrowserHost{Host: "img.example.com", Requests: 30, Failed: 30, Types: []string{"image"}, Errors: map[string]int{timeout: 30}}
		f := &probe.SlowFile{URL: "https://img.example.com/failed.png", Host: h.Host, Kind: "image", ImageGET: true, Error: timeout}
		return probe.BrowserResult{Status: "ok", DomMs: 200, Requests: 31, Failed: 30, Hosts: []*probe.BrowserHost{h}, Slow: []*probe.SlowFile{f}}
	}
	res, err := probe.Run(context.Background(), env, "shop.example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := res.Facts()
	if got := rules.Match(rs, f); got.ID != "content_image_dns" || got.Confidence != "likely" ||
		f["res.image_host"] != "img.example.com" || f["res.image_alt"] != "Quad9 (9.9.9.9)" ||
		f["res.image_system"] != "0/2" || f["res.image_alt_score"] != "2/2" {
		t.Errorf("verdict %+v, facts %v", got, f)
	}
	if attempts.Load() != 2 || lookups.Load() != 6 {
		t.Errorf("image GETs %d, public lookups %d", attempts.Load(), lookups.Load())
	}
	for _, step := range res.Steps {
		if step.ID == "res" && step.Evidence["image_sample"] != "https://img.example.com/failed.png" {
			t.Errorf("wrong sample in the report: %v", step.Evidence["image_sample"])
		}
	}
}
