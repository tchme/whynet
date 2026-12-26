package health

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"syscall"
	"testing"
)

func TestProxyNeedsLocalRefusal(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connectex", Err: syscall.Errno(10061)}}
	dial := func(_ context.Context, _, addr string) (net.Conn, error) {
		switch addr {
		case "proxy.invalid:80":
			return nil, &net.DNSError{Name: "proxy.invalid", IsNotFound: true}
		case "192.0.2.1:80":
			return nil, syscall.Errno(10065) // WSAEHOSTUNREACH
		case "127.0.0.1:81":
			return nil, context.DeadlineExceeded
		case "127.0.0.1:82":
			return nil, errors.New("connection refused")
		case "localhost:83":
			return nil, &net.DNSError{Name: "localhost", UnwrapErr: syscall.ECONNREFUSED}
		case "localhost:84":
			return nil, &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.4")}, Err: syscall.ECONNREFUSED}
		case "[::1]:80":
			return nil, syscall.ECONNREFUSED
		case "listener.invalid:443":
			conn, peer := net.Pipe()
			peer.Close()
			return conn, nil
		}
		return nil, refused
	}
	for _, tc := range []struct{ setting, want string }{
		{"proxy.invalid", "unknown"},
		{"192.0.2.1", "unknown"},
		{"192.0.2.2", "unknown"}, // a remote refusal
		{"127.0.0.1:81", "unknown"},
		{"127.0.0.1:82", "unknown"},
		{"localhost:83", "unknown"},
		{"localhost:84", "unknown"},
		{"127.0.0.1:80;[::1]:80", "dead"},
		{"127.0.0.1:80;proxy.invalid", "unknown"},
		{"proxy.invalid;127.0.0.1:80", "unknown"},
		{"http=proxy.invalid;https=https://user:pass@listener.invalid", "ok"},
	} {
		if got := dialProxy(t.Context(), proxyAddrs(tc.setting), dial); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.setting, got, tc.want)
		}
	}
}

func TestPACNeedsConfirmedFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/404", http.StatusFound)
			return
		}
		status, _ := strconv.Atoi(r.URL.Path[1:])
		w.WriteHeader(status)
	}))
	defer s.Close()
	if got := pacState(t.Context(), s.URL+"/redirect"); got != "unknown" {
		t.Errorf("a missing redirect target is not a missing PAC URL: %q", got)
	}
	for status, want := range map[int]string{
		200: "ok", 404: "dead", 410: "dead", 407: "unknown", 503: "unknown", 504: "unknown",
	} {
		if got := pacState(t.Context(), s.URL+"/"+strconv.Itoa(status)); got != want {
			t.Errorf("HTTP %d: got %q, want %q", status, got, want)
		}
	}
}
