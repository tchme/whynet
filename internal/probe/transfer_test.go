package probe

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"
)

const rtoFailure = "net::ERR_QUIC_PROTOCOL_ERROR.QUIC_TOO_MANY_RTOS"

func TestTransferHAR(t *testing.T) {
	entry := map[string]any{"url": "https://cdn.example.com/image.webp", "type": "image", "error": rtoFailure, "time": 6611}
	data := bytes.ReplaceAll(harText(t, false, padded(entry, entry)...), []byte("[2a02:6b8::1]"), []byte("8.8.8.8"))
	rec, err := ParseHAR(data, Markers{})
	if err != nil {
		t.Fatal(err)
	}
	s := OwnStep(rec, &Result{})
	if s.Facts["transfer.rtos"] != "2" || s.Facts["transfer.hosts"] != "cdn.example.com" || rec.transfer.sample.target != entry["url"] {
		t.Fatal(s.Facts, rec.transfer)
	}
	env := DefaultEnv(Markers{})
	env.Lookup = func(context.Context, string) ([]string, error) { return []string{"127.0.0.1"}, nil }
	CompareOwnTransfer(t.Context(), env, rec, &s)
	if s.Facts["transfer.h3"] != "" {
		t.Fatal("retried a local address")
	}
	for _, bad := range []string{"http://cdn.example.com/a.js", "https://cdn.example.com/a.js?secret", "https://user@cdn.example.com/a.js", "https://cdn.example.com:8443/a.js", "https://cdn.example.com/api"} {
		var c transferCheck
		c.observe("cdn.example.com", bad, "", rtoFailure, true)
		if c.sample.target != "" {
			t.Fatal(bad)
		}
	}
	var c transferCheck
	c.observe("cdn.example.com", entry["url"].(string), "", rtoFailure, false)
	c.observe("cdn.example.com", entry["url"].(string), "", "net::ERR_CONNECTION_RESET", true)
	if c.sample.target != "" || c.failures != 1 {
		t.Fatal(c)
	}
}

func TestTransferPair(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request")
		}
		if r.URL.Path == "/redirect.js" {
			http.Redirect(w, r, "/other", 302)
			return
		}
		if r.ProtoMajor == 3 && r.URL.Path == "/stall.js" {
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Write([]byte(strings.Repeat("x", 70000)))
	})
	tcp := httptest.NewUnstartedServer(handler)
	tcp.EnableHTTP2 = true
	tcp.StartTLS()
	defer tcp.Close()
	addr := tcp.Listener.Addr().String()
	udp, err := net.ListenPacket("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	h3 := &http3.Server{Handler: handler, TLSConfig: &tls.Config{Certificates: tcp.TLS.Certificates}}
	go h3.Serve(udp)
	defer h3.Close()
	env := DefaultEnv(Markers{})
	env.RootCAs = x509.NewCertPool()
	env.RootCAs.AddCert(tcp.Certificate())
	for _, tc := range []struct{ path, h2, h3 string }{{"/ok.js", "ok", "ok"}, {"/redirect.js", "http", "http"}, {"/stall.js", "ok", "timeout"}} {
		t.Run(tc.path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
			runTransferPair(ctx, env, transferSample{"https://example.com" + tc.path, "example.com"}, &s, addr)
			if s.Facts["transfer.h2"] != tc.h2 || s.Facts["transfer.h3"] != tc.h3 {
				t.Fatal(s)
			}
			if tc.h3 == "ok" && s.Evidence["h3"].(transferResult).Bytes != 65536 {
				t.Fatal(s)
			}
		})
	}
}

func TestDelayedNetlog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "net.json")
	tail := netlogTail{path: path, p: newNetlogParser("ozon.ru")}
	tail.read()
	if tail.finished() {
		t.Fatal("missing log treated as complete")
	}
	if err := os.WriteFile(path, []byte(testNetlog+"]\n}"), 0600); err != nil {
		t.Fatal(err)
	}
	tail.read()
	if !tail.finished() || len(tail.p.agg.order) != 4 {
		t.Fatal("missed delayed log")
	}
}
