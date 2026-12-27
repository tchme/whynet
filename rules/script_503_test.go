package rules_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestScript503Summary(t *testing.T) {
	rs, _, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	cert, pool := labCert(t, "example.com")
	var requests atomic.Int32
	page := serveWith(t, cert, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><body>Example</body></html>")
	})
	l := lab{pool: pool, routes: map[string]string{"10.0.0.1:443": page}}
	env := l.env([]string{"10.0.0.1"}, nil, []string{"10.0.0.1"}, nil)
	env.Timeout = time.Second
	env.Browser = func(context.Context, string) probe.BrowserResult {
		return probe.BrowserResult{Status: "ok", DomMs: 75, LoadMs: 620, Requests: 2,
			Hosts: []*probe.BrowserHost{{Host: "example.com", Requests: 2}},
			Slow:  []*probe.SlowFile{{Host: "example.com", URL: "https://example.com/app.js", Kind: "script", Ms: 500, Error: "HTTP 503"}},
		}
	}
	res, err := probe.Run(t.Context(), env, "example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	f := res.Facts()
	v := rules.Match(rs, f)
	if f["http.status"] != "200" || v.ID != "browser_script_unavailable" {
		t.Fatalf("HTML %s, script HTTP 503: got %s, want browser_script_unavailable", f["http.status"], v.ID)
	}
	if f["br.failed"] != "0" || f["br.late"] != "" || f["res.retry"] != "" || requests.Load() != 1 {
		t.Fatalf("script HTTP response became a transfer failure, delay or retry: %v", f)
	}
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		d := tx.SiteDiagnosis(v.ID, f)
		note := tx.Note(f, true)
		if !strings.Contains(d.Title+d.Explain, "HTTP 503") || d.Advice == "" || !strings.Contains(note, "HTTP 503") || strings.Contains(d.Title+d.Explain+d.Advice+note, "{") {
			t.Errorf("%s: incomplete summary or details: %+v %q", lang, d, note)
		}
	}
}
