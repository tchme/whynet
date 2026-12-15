package etw

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

const testKey = "0123456789abcdef0123456789abcdef"

type accepted struct {
	conn net.Conn
	rd   *bufio.Reader
	err  error
}

// serveAccept starts accept on a loopback listener and returns its address and the answer.
func serveAccept(t *testing.T, wait time.Duration) (string, <-chan accepted) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan accepted, 1)
	go func() {
		c, rd, err := accept(ln.(*net.TCPListener), testKey, wait)
		out <- accepted{c, rd, err}
	}()
	return ln.Addr().String(), out
}

func result(t *testing.T, ch <-chan accepted) accepted {
	t.Helper()
	select {
	case a := <-ch:
		if a.conn != nil {
			t.Cleanup(func() { a.conn.Close() })
		}
		return a
	case <-time.After(10 * time.Second):
		t.Fatal("accept did not return")
		return accepted{}
	}
}

// closedByPeer reports whether the connection is closed (or reset) by the other side within wait.
func closedByPeer(c net.Conn, wait time.Duration) bool {
	c.SetReadDeadline(time.Now().Add(wait))
	_, err := io.Copy(io.Discard, c)
	return !errors.Is(err, os.ErrDeadlineExceeded)
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestAcceptChecksKey(t *testing.T) {
	addr, ch := serveAccept(t, 10*time.Second)
	wrong := dial(t, addr)
	wrong.Write([]byte("not-the-key\n"))
	if !closedByPeer(wrong, 3*time.Second) {
		t.Error("a wrong key was not dropped")
	}
	empty := dial(t, addr)
	empty.Write([]byte("\n"))
	if !closedByPeer(empty, 3*time.Second) {
		t.Error("an empty line was not dropped")
	}
	dial(t, addr).Close() // disconnects at once
	good := dial(t, addr)
	good.Write([]byte(testKey + "\nwhat comes behind\n"))
	a := result(t, ch)
	if a.err != nil {
		t.Fatal(a.err)
	}
	if s, err := a.rd.ReadString('\n'); err != nil || s != "what comes behind\n" {
		t.Errorf("behind the key: %q, %v", s, err)
	}
}

// A local program that sends bytes without a newline must not make accept keep them all (it held 3.1 GB
// in one 2 s turn before the line was bounded) nor hold the turn until the read deadline.
func TestAcceptRejectsOversizedLine(t *testing.T) {
	addr, ch := serveAccept(t, 10*time.Second)
	flood := dial(t, addr)
	go func() {
		junk := []byte(strings.Repeat("x", 64<<10))
		for flood.SetWriteDeadline(time.Now().Add(3 * time.Second)); ; {
			if _, err := flood.Write(junk); err != nil {
				return
			}
		}
	}()
	start := time.Now()
	if !closedByPeer(flood, time.Second) {
		t.Fatalf("not closed within 1 s (waited %v): the line is not bounded", time.Since(start))
	}
	good := dial(t, addr)
	good.Write([]byte(testKey + "\n"))
	if a := result(t, ch); a.err != nil {
		t.Fatal(a.err)
	}
}

func TestAcceptGivesUp(t *testing.T) {
	_, ch := serveAccept(t, 100*time.Millisecond)
	if a := result(t, ch); a.err == nil {
		t.Fatal("accept returned a connection nobody made")
	}
}

// helperRun runs HelperMain against a listener served by accept; the job names are never udp or frames.
func helperRun(t *testing.T, jobs map[string]Job, name string, wait time.Duration) (done <-chan error, ran *bool, ch <-chan accepted) {
	addr, ch := serveAccept(t, wait)
	r := new(bool)
	d := make(chan error, 1)
	go func() {
		var err error
		*r, err = HelperMain([]string{HelperFlag, addr, testKey, name, "5"}, jobs)
		d <- err
	}()
	return d, r, ch
}

func TestHelperRunsJob(t *testing.T) {
	jobs := map[string]Job{"echo": func(rw *bufio.ReadWriter) error {
		s, err := rw.ReadString('\n')
		if err != nil {
			return err
		}
		_, err = rw.WriteString("got:" + s)
		return err
	}}
	done, _, ch := helperRun(t, jobs, "echo", 3*time.Second)
	a := result(t, ch)
	if a.err != nil {
		t.Fatal(a.err)
	}
	a.conn.SetDeadline(time.Now().Add(5 * time.Second))
	a.conn.Write([]byte("hello\n"))
	if s, err := a.rd.ReadString('\n'); err != nil || s != "got:hello\n" {
		t.Errorf("answer %q, %v", s, err)
	}
	if _, err := a.rd.ReadByte(); err != io.EOF {
		t.Errorf("the connection stays open after the job: %v", err)
	}
	if err := <-done; err != nil {
		t.Errorf("job error: %v", err)
	}

	boom := errors.New("boom")
	done, _, ch = helperRun(t, map[string]Job{"echo": func(*bufio.ReadWriter) error { return boom }}, "echo", 3*time.Second)
	if a := result(t, ch); a.err != nil {
		t.Fatal(a.err)
	}
	if err := <-done; !errors.Is(err, boom) {
		t.Errorf("the job's own error: %v", err)
	}
}

func TestHelperRefusesUnknownJob(t *testing.T) {
	for _, name := range []string{"format", "FIX", "fix ", ""} {
		called := false
		jobs := map[string]Job{"fix": func(*bufio.ReadWriter) error { called = true; return nil }}
		done, ran, ch := helperRun(t, jobs, name, 300*time.Millisecond)
		if err := <-done; err == nil || !*ran {
			t.Errorf("%q: ran %v, error %v", name, *ran, err)
		}
		if a := result(t, ch); a.err == nil { // nobody connects: accept gives up
			t.Errorf("%q: the helper connected", name)
		}
		if called {
			t.Errorf("%q: ran the fix job", name)
		}
	}
}

func TestHelperJobTimeLimit(t *testing.T) {
	addr, ch := serveAccept(t, 3*time.Second)
	start := time.Now()
	err := runJob(addr, testKey, func(rw *bufio.ReadWriter) error {
		_, err := rw.ReadString('\n') // the window stays silent
		return err
	}, 200*time.Millisecond)
	if err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("silent window: error %v after %v", err, time.Since(start))
	}
	result(t, ch)
}
