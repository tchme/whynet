package rules_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestHARHTTPFailure(t *testing.T) {
	rs, _, _ := rules.Load()
	for _, status := range []int{404, 503} {
		body := fmt.Sprintf("{\"request\":{\"url\":\"https://example.com/app.js\"},\"response\":{\"status\":%d},\"_resourceType\":\"script\"}", status)
		data := "{\"log\":{\"pages\":[{\"id\":\"p\",\"title\":\"https://example.com/\"}],\"entries\":[" + strings.Repeat("{\"request\":{\"url\":\"https://example.com/\"},\"response\":{\"status\":200}},", 4) + body + "]}}"
		rec, err := probe.ParseHAR([]byte(data), probe.Markers{})
		if err != nil {
			t.Fatal(err)
		}
		res := &probe.Result{Steps: []probe.Step{{ID: "browser", Facts: map[string]string{"tls.status": "ok", "http.class": "2xx", "br.status": "unavailable"}, Evidence: map[string]any{"browser": probe.BrowserResult{Status: "unavailable"}}}}}
		res.Steps = append(res.Steps, probe.OwnStep(rec, res))
		if len(rec.Files) != 1 || rules.Match(rs, res.Facts()).ID != "own_failed" {
			t.Fatalf("HTTP %d: %v", status, res.Facts())
		}
	}
}

func TestEmptyVisibleWindow(t *testing.T) {
	rs, _, _ := rules.Load()
	cert, pool := labCert(t, "example.com")
	page := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
	l := lab{pool: pool, routes: map[string]string{"10.0.0.1:443": page}}
	env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
	env.Timeout = time.Second
	env.BrowserAlways = true
	env.Browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", Visible: true}
	}
	res, err := probe.Run(t.Context(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := rules.Match(rs, res.Facts()).ID; got != "browser_empty" || res.Facts()["br.status"] != "empty" || res.Steps[5].Status != "warn" {
		t.Fatal(got)
	}
}

func TestDNSTimeoutIsNotDeadLink(t *testing.T) {
	cert, pool := labCert(t, "example.com")
	page := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html></html>")) })
	l := lab{pool: pool, routes: map[string]string{"10.0.0.1:443": page}}
	env := l.env(nil, nil, nil, nil)
	env.Lookup = func(_ context.Context, h string) ([]string, error) {
		if h == "example.com" {
			return []string{"10.0.0.1"}, nil
		}
		return nil, &net.DNSError{Err: "timeout", Name: h, IsTimeout: true}
	}
	env.DoH = func(_ context.Context, h string) (probe.DoHAnswer, error) {
		if h == "example.com" {
			return probe.DoHAnswer{IPs: []string{"10.0.0.1"}}, nil
		}
		return probe.DoHAnswer{}, context.DeadlineExceeded
	}
	env.Browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", DomMs: 30, Requests: 2, Failed: 1, Hosts: []*probe.BrowserHost{{Host: "cdn.example.com", Requests: 1, Failed: 1, Errors: map[string]int{"net::ERR_NAME_NOT_RESOLVED": 1}, Types: []string{"script"}}}}
	}
	res, err := probe.Run(t.Context(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	rs, _, _ := rules.Load()
	f := res.Facts()
	if f["res.browser_dead"] == "true" || rules.Match(rs, f).ID == "all_ok" {
		t.Fatalf("DNS timeout ignored: %v", f)
	}
}
