package probe

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A page can fire load and then start a batch of lazy images. A silent
// connection for 3 s shouldn't end observation just before hungAfter.
func TestImageObservation(t *testing.T) {
	a := newAgg()
	a.event("Network.requestWillBeSent", []byte(`{"requestId":"doc","type":"Document","timestamp":10,"request":{"url":"https://shop.example.com/"}}`))
	a.event("Network.loadingFinished", []byte(`{"requestId":"doc","timestamp":10.75}`))
	if !a.settled(1500*time.Millisecond, 2*time.Second) {
		t.Fatal("no active requests")
	}
	a.event("Network.requestWillBeSent", []byte(`{"requestId":"ping","type":"XHR","timestamp":11,"request":{"url":"https://shop.example.com/events"}}`))
	if !a.settled(3500*time.Millisecond, 4*time.Second) || a.settled(time.Second, 2*time.Second) {
		t.Fatal("a long poll must not prolong a quiet page")
	}
	for i := range 30 {
		a.event("Network.requestWillBeSent", fmt.Appendf(nil, `{"requestId":"img%d","type":"Image","timestamp":11.5,"request":{"method":"GET","url":"https://img.example.com/%d.png"}}`, i, i))
	}
	if a.settled(3500*time.Millisecond, 4*time.Second) {
		t.Fatal("30 images are still waiting for a response")
	}
	if !a.settled(500*time.Millisecond, afterLoad+time.Millisecond) {
		t.Fatal("the post-load budget must still apply")
	}
	a.lastTs = 16.75
	r := a.result()
	if r.Failed != 30 || len(r.Slow) != 30 || !imageCandidate(r.Slow[0]) {
		t.Fatalf("missed silent image requests: failed=%d slow=%d", r.Failed, len(r.Slow))
	}
}

func TestBrowserImageProgress(t *testing.T) {
	a := newAgg()
	add := func(id, host string, req cdpReq) {
		req.host, req.kind, req.url = host, "image", "https://"+host+"/"+id+".png"
		a.order = append(a.order, id)
		a.reqs[id] = &req
	}
	a.order = []string{"doc"}
	a.reqs["doc"] = &cdpReq{kind: "document", host: "shop.example.com", url: "https://shop.example.com/", start: 10, end: 10.75, done: true}
	add("ok", "img.example.com", cdpReq{start: 11, end: 13.125, status: 200, responded: true, done: true})
	add("notfound", "img.example.com", cdpReq{start: 11, end: 13.5, status: 404, responded: true, done: true})
	add("abort", "img.example.com", cdpReq{start: 11, end: 14, aborted: true, done: true})
	add("waiting", "other.example.com", cdpReq{start: 12})
	add("downloading", "other.example.com", cdpReq{start: 12, status: 200, responded: true})
	add("ad", "ads.example.com", cdpReq{start: 11, end: 14.5, done: true, status: 200, responded: true})
	add("own", "own.example.com", cdpReq{start: 12})
	a.lastTs = 14.75
	r := a.result()
	r.DomMs, r.PaintMs = 1500, 1050
	p := prober{ctx: t.Context(), host: "shop.example.com", pageOK: true, env: Env{
		Markers: Markers{Ads: []string{"ads.example.com"}, BrowserOwn: []string{"own.example.com"}},
		Browser: func(context.Context, string) BrowserResult { return r },
	}}
	run := func() map[string]string {
		s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
		p.browser(&s)
		if !r.Visible && len(r.Hosts) != 0 {
			got := s.Evidence["browser"].(BrowserResult).Images
			want := ImageProgress{Total: 4, Received: 1, Pending: 2, LastMs: 3125}
			if got == nil || *got != want {
				t.Fatalf("image comparison data = %+v want %+v", got, want)
			}
		}
		return s.Facts
	}
	facts := run()
	for k, want := range map[string]string{"br.paint_s": "1.1", "br.images_ok": "1", "br.images_total": "4", "br.images_pending": "2", "br.images_pending_hosts": "other.example.com", "br.last_image_s": "3.1", "br.failed": "0"} {
		if facts[k] != want {
			t.Errorf("%s got %q want %q (%v)", k, facts[k], want, facts)
		}
	}
	r.Visible = true
	if f := run(); f["br.paint_s"] != "" || f["br.last_image_s"] != "" {
		t.Fatal("a multi-page recording has no single page clock", f)
	}
	r.Visible = false
	r.PaintMs = 0
	r.Hosts = nil
	if f := run(); f["br.paint_s"] != "" || f["br.images_total"] != "" {
		t.Fatal("missing timing must not look like zero", f)
	}
}
