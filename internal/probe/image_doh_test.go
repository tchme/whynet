package probe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestImageDoH(t *testing.T) {
	const host = "img.example.com"
	const media = "application/dns-message"
	name := dnsmessage.MustNewName(host + ".")
	alias := dnsmessage.MustNewName("assets.example.com.")
	q := dnsmessage.Question{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	record := func(n dnsmessage.Name, data dnsmessage.ResourceBody) dnsmessage.Resource {
		return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: n, Class: dnsmessage.ClassINET}, Body: data}
	}
	for _, scenario := range []string{"ok", "redirect", "html", "oversize", "malformed", "truncated", "wrong name", "wrong type", "wrong ID", "not response", "alias loop", "nxdomain", "servfail", "untrusted"} {
		t.Run(scenario, func(t *testing.T) {
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/dns-query" || r.Header.Get("Content-Type") != media || r.Header.Get("Accept") != media || r.Header.Get("Cookie") != "" {
					t.Errorf("unexpected request %s %s %v", r.Method, r.URL, r.Header)
					http.Error(w, "bad request", 400)
					return
				}
				data, err := io.ReadAll(r.Body)
				var m dnsmessage.Message
				if err != nil || m.Unpack(data) != nil || m.Response || !m.RecursionDesired || len(m.Questions) != 1 || m.Questions[0] != q {
					t.Error("wrong query")
					return
				}
				m.Response = true
				m.Answers = []dnsmessage.Resource{
					record(dnsmessage.MustNewName("unrelated.example.com."), &dnsmessage.AResource{A: [4]byte{11, 0, 0, 5}}),
					record(alias, &dnsmessage.AResource{A: [4]byte{11, 0, 0, 2}}),
					record(name, &dnsmessage.CNAMEResource{CNAME: alias}),
					record(alias, &dnsmessage.AResource{A: [4]byte{11, 0, 0, 3}}),
				}
				w.Header().Set("Content-Type", media)
				switch scenario {
				case "redirect":
					http.Redirect(w, r, "/other", 307)
					return
				case "html":
					w.Header().Set("Content-Type", "text/html")
				case "oversize":
					w.Write(make([]byte, 1<<16))
					return
				case "malformed":
					w.Write([]byte{1, 2})
					return
				case "truncated":
					m.Truncated = true
				case "wrong name":
					m.Questions[0].Name = alias
				case "wrong type":
					m.Questions[0].Type = dnsmessage.TypeAAAA
				case "wrong ID":
					m.ID++
				case "not response":
					m.Response = false
				case "alias loop":
					m.Answers = []dnsmessage.Resource{record(name, &dnsmessage.CNAMEResource{CNAME: name})}
				case "nxdomain":
					m.RCode = dnsmessage.RCodeNameError
					m.Answers = nil
				case "servfail":
					m.RCode = dnsmessage.RCodeServerFailure
				}
				body, err := m.Pack()
				if err != nil {
					t.Error(err)
					return
				}
				w.Write(body)
			}))
			defer s.Close()
			tr := s.Client().Transport
			if scenario == "untrusted" {
				tr = &http.Transport{}
			}
			ips, err := imageDoH(t.Context(), tr, s.URL+"/dns-query", host)
			if scenario == "ok" {
				if err != nil || !slices.Equal(ips, []string{"11.0.0.2", "11.0.0.3"}) {
					t.Fatalf("addresses=%v err=%v", ips, err)
				}
			} else if err == nil || len(ips) != 0 || errors.Is(err, ErrNXDomain) != (scenario == "nxdomain") {
				t.Errorf("addresses=%v err=%v", ips, err)
			}
		})
	}
}

func TestImageResolverSelection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, r := range imageResolvers {
		if ips, err := lookupDNS(ctx, r.Server, "img.example.com"); err == nil || len(ips) != 0 {
			t.Errorf("%s ignored cancellation", r.Name)
		}
	}
	if _, err := lookupDNS(t.Context(), "127.0.0.1", "img.example.com"); err == nil {
		t.Error("unexpected resolver accepted")
	}
	p := imageProber(t)
	rows := p.compareImageDNS()
	if len(rows) != 4 || rows[0].DoH != "" || rows[1].DoH != "https://dns.google/dns-query" || rows[2].DoH != "https://cloudflare-dns.com/dns-query" || rows[3].DoH != "https://dns.quad9.net/dns-query" {
		t.Fatalf("wrong resolver evidence %+v", rows)
	}
}
