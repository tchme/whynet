package probe

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The test binary is its own child: quicChild runs it with one of these words.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "child-panic": // like a panic inside x/net/quic: in a goroutine nobody can recover
			go func() { panic("boom in the package") }()
			select {}
		case "child-garbage":
			fmt.Println("not json")
			return
		case "child-hang":
			fmt.Fprintln(os.Stderr, "hanging")
			time.Sleep(time.Hour)
		case "child-sleep": // a stand-in for the browser
			time.Sleep(time.Hour)
		case "child-job-parent", "child-nojob-parent": // starts a sleeping "browser", ties it to itself (or not), says its pid, waits to be killed
			cmd := exec.Command(os.Args[0], "child-sleep")
			cmd.Start()
			if os.Args[1] == "child-job-parent" {
				dieWithUs(cmd.Process)
			}
			fmt.Println(cmd.Process.Pid)
			time.Sleep(time.Hour)
		case "child-parent": // starts a real child, says its pid and waits to be killed
			cmd := exec.Command(os.Args[0], QUICFlag, "192.0.2.1", "example.com")
			in, _ := cmd.StdinPipe()
			cmd.Start()
			fmt.Println(cmd.Process.Pid)
			time.Sleep(time.Hour)
			in.Close()
		}
		if QUICMain(os.Args[1:]) {
			return
		}
	}
	os.Exit(m.Run())
}

// A fast negative result must not turn an optional probe into a warning
// just because the browser step took long enough for it to finish.
func TestQUICOptional(t *testing.T) {
	for _, tc := range []struct {
		name                string
		page, offered       bool
		class, port         string
		status, measurement string
	}{
		{"Steam closed", true, false, "closed", "", "skip", "closed"},
		{"port answered", true, false, "timeout", "open", "skip", "silent"},
		{"explicit offer", true, true, "timeout", "open", "warn", "silent"},
		{"no HTTPS response", false, false, "timeout", "open", "warn", "silent"},
		{"working unadvertised HTTP/3", true, false, "ok", "", "ok", "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &prober{ip: "192.0.2.1", host: "example.com", pageOK: tc.page, h3Offered: tc.offered, quicDone: make(chan QUICTry, 1), quicStop: func() {}}
			p.quicDone <- QUICTry{Class: tc.class, Port: tc.port, Evidence: map[string]any{"ms": 168, "addr": p.ip + ":443", "sni": p.host}}
			s := Step{Facts: map[string]string{}, Evidence: map[string]any{}}
			p.quic(&s)
			if s.Status != tc.status || s.Facts["quic.status"] != tc.measurement || s.Facts["quic.port"] != tc.port ||
				s.Evidence["handshake"].(map[string]any)["ms"] != 168 {
				t.Fatalf("unexpected HTTP/3 result: %+v", s)
			}
		})
	}
}

// A child that panics, prints garbage or hangs never stops the check, and is no evidence of a block.
func TestQUICChildFailures(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Alt-Svc", `h3=":443"`) // offered, so the step waits for the child
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	for word, want := range map[string]string{"child-panic": "boom in the package", "child-garbage": "not json", "child-hang": "did not end"} {
		t.Run(word, func(t *testing.T) {
			// The step waits twice this long: more than the second a -race child sleeps before it exits.
			env := Env{Timeout: 1500 * time.Millisecond, RootCAs: roots,
				Lookup: func(context.Context, string) ([]string, error) { return []string{"10.0.0.1"}, nil },
				DoH:    func(context.Context, string) (DoHAnswer, error) { return DoHAnswer{IPs: []string{"10.0.0.1"}}, nil },
				Local:  func(context.Context, string, Markers) Local { return Local{} },
				Dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, n, srv.Listener.Addr().String())
				},
				QUIC: func(ctx context.Context, _, _ string) QUICTry { return quicChild(ctx, word) },
			}
			start := time.Now()
			res, err := Run(context.Background(), env, "example.com", nil)
			if err != nil {
				t.Fatal(err)
			}
			f, last := res.Facts(), res.Steps[len(res.Steps)-1]
			if f["http.status"] != "200" || f["quic.status"] != "error" || last.Status != "skip" {
				t.Errorf("facts %v, quic step %+v", f, last)
			}
			if !strings.Contains(fmt.Sprint(last.Evidence), want) {
				t.Errorf("evidence lost the reason: %v", last.Evidence)
			}
			t.Logf("%s in %v: %.300v", word, time.Since(start), last.Evidence)
		})
	}
}

func TestQUICChildArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"192.0.2.1"}, {"host", "example.com"}, {"192.0.2.1:53", "example.com"}, {"fe80::1%eth0", "example.com"},
		{"192.0.2.1", "example.com/path"}, {"192.0.2.1", "http://example.com"}, {"192.0.2.1", "EXAMPLE.com"}, {"192.0.2.1", "-x"}, {"192.0.2.1", "example.com", "more"}} {
		if addr, host, ok := quicTarget(args); ok {
			t.Errorf("%v accepted as %s %s", args, addr, host)
		}
	}
	if addr, host, ok := quicTarget([]string{"192.0.2.1", "example.com"}); !ok || addr != "192.0.2.1:443" || host != "example.com" {
		t.Error("a good pair was refused")
	}
	if got := quicChild(context.Background(), QUICFlag, "x", "y"); got.Class != "error" || got.Evidence["error"] != "bad arguments" {
		t.Errorf("child: %+v", got)
	}
}

// The child ends when its parent is killed, long before its own time limit.
func TestQUICChildDiesWithParent(t *testing.T) {
	parent := exec.Command(os.Args[0], "child-parent")
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Fscan(out, &pid); err != nil {
		t.Fatal(err)
	}
	child, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	parent.Process.Kill()
	parent.Wait()
	start := time.Now()
	gone := make(chan struct{})
	go func() { child.Wait(); close(gone) }()
	select {
	case <-gone:
		t.Logf("gone after %v", time.Since(start))
	case <-time.After(2 * time.Second):
		child.Kill()
		t.Error("the child outlived its parent")
	}
}
