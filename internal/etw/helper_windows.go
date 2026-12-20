package etw

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// HelperFlag starts whynet as the elevated helper:
// `whynet.exe -helper <addr> <key> <udp|frames|udp,frames|fix> <seconds>`.
const HelperFlag = "-helper"

// helperCap: the helper stops by itself after the time it was given, never later than this,
// whatever the window does (a stability check records 1 hour at most).
const helperCap = 61 * time.Minute

// ErrDeclined means the person said no to the administrator prompt.
var ErrDeclined = errors.New("etw: the administrator prompt was declined")

// Elevated reports whether this process runs as administrator.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// line is one line of the helper's stream.
type line struct {
	U *Packet  `json:",omitempty"`
	F *Frame   `json:",omitempty"`
	R *Traffic `json:",omitempty"`
	S *Traffic `json:",omitempty"`
}

func jobs(h Handlers) string {
	var j []string
	if h.Packet != nil {
		j = append(j, "udp")
	}
	if h.Frame != nil {
		j = append(j, "frames")
	}
	if h.Receive != nil {
		j = append(j, "receive")
	}
	if h.Send != nil {
		j = append(j, "send")
	}
	return strings.Join(j, ",")
}

// Stream records what h asks for until stop is called, or for limit at most, always through an
// elevated copy of this exe (a UAC prompt; none when this process already runs as administrator;
// ErrDeclined when the person refuses). Never in this process: the helper stops its session when the
// connection breaks, however this process died, so a kill cannot leave a session behind.
// h's funcs are called from one goroutine at a time.
func Stream(h Handlers, limit time.Duration) (stop func() error, err error) {
	if h.Packet == nil && h.Frame == nil && h.Receive == nil && h.Send == nil {
		return nil, errors.New("etw: nothing to record")
	}
	conn, rd, err := Elevate(jobs(h), limit)
	if err != nil {
		return nil, err
	}
	return receiveStream(conn, rd, h)
}

func receiveStream(conn net.Conn, rd *bufio.Reader, h Handlers) (func() error, error) {
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	ready, err := rd.ReadString('\n')
	if err != nil || ready != "ready\n" {
		conn.Close()
		return nil, errors.New("etw: recording did not start")
	}
	conn.SetReadDeadline(time.Time{})
	var streamErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		dec := json.NewDecoder(rd)
		for {
			var l line
			if err := dec.Decode(&l); err != nil {
				if !errors.Is(err, net.ErrClosed) {
					streamErr = err
				}
				return
			}
			if l.U != nil && h.Packet != nil {
				h.Packet(*l.U)
			}
			if l.F != nil && h.Frame != nil {
				h.Frame(*l.F)
			}
			if l.R != nil && h.Receive != nil {
				h.Receive(*l.R)
			}
			if l.S != nil && h.Send != nil {
				h.Send(*l.S)
			}
		}
	}()
	return sync.OnceValue(func() error {
		conn.Close()
		<-done
		return streamErr
	}), nil
}

// Elevate starts an elevated copy of this exe as the helper for job (UAC prompt; ErrDeclined when
// the person refuses) and returns its connection once it proved itself with the one-time key.
func Elevate(job string, limit time.Duration) (net.Conn, *bufio.Reader, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer ln.Close()
	k := make([]byte, 16)
	rand.Read(k)
	key := hex.EncodeToString(k)
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	// ShellExecute "runas" returns once the prompt is answered.
	args := strings.Join([]string{HelperFlag, ln.Addr().String(), key, job, strconv.Itoa(int(limit.Seconds()))}, " ")
	if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe),
		windows.StringToUTF16Ptr(args), nil, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return nil, nil, ErrDeclined
		}
		return nil, nil, err
	}
	return accept(ln.(*net.TCPListener), key, 15*time.Second)
}

// accept waits for the helper: the first line must be the key; anything else is dropped. The
// reader carries on after the key: packets may already sit behind it.
// shortcut: one connection at a time, so a silent local program can use up 2 s of the 15 s (the
// recording then fails with "the helper did not connect", nobody gets in); read them in parallel
// if a report shows the helper losing to another program.
func accept(ln *net.TCPListener, key string, wait time.Duration) (net.Conn, *bufio.Reader, error) {
	ln.SetDeadline(time.Now().Add(wait))
	for {
		c, err := ln.Accept()
		if err != nil {
			return nil, nil, errors.New("etw: the helper did not connect: " + err.Error())
		}
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		rd := bufio.NewReader(c)
		// ReadSlice stops at bufio's 4 KB (ErrBufferFull): a local program cannot make us hold more.
		line, err := rd.ReadSlice('\n')
		if err == nil && strings.TrimSpace(string(line)) == key {
			c.SetReadDeadline(time.Time{})
			return c, rd, nil
		}
		c.Close()
	}
}

// Job is a helper job other than recording: it talks to the window over rw (after the key) and
// returns when done. The helper exits after it.
type Job func(rw *bufio.ReadWriter) error

// HelperMain runs the elevated helper when args (os.Args[1:]) start with HelperFlag; ran is false
// otherwise, and the caller starts as usual. jobs are the extra jobs by name (the health fixes).
func HelperMain(args []string, jobs map[string]Job) (ran bool, err error) {
	if len(args) != 5 || args[0] != HelperFlag {
		return false, nil
	}
	secs, err := strconv.Atoi(args[4])
	if err != nil || secs <= 0 {
		return true, errors.New("etw: bad helper time limit")
	}
	limit := time.Duration(secs) * time.Second
	if job, ok := jobs[args[3]]; ok {
		return true, runJob(args[1], args[2], job, limit)
	}
	return true, runHelper(args[1], args[2], strings.Split(args[3], ","), limit)
}

// dialWindow connects back to the window (127.0.0.1 only) and proves itself with the key.
func dialWindow(addr, key string) (net.Conn, error) {
	if host, _, err := net.SplitHostPort(addr); err != nil || host != "127.0.0.1" {
		return nil, errors.New("etw: the helper only talks to 127.0.0.1")
	}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write([]byte(key + "\n")); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// runJob runs one job for the window, for limit at most (capped like the recordings).
func runJob(addr, key string, job Job, limit time.Duration) error {
	conn, err := dialWindow(addr, key)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(min(limit, helperCap)))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	err = job(rw)
	if ferr := rw.Flush(); err == nil {
		err = ferr
	}
	return err
}

// runHelper is the elevated side: it connects to the window, proves itself with the key and sends
// every UDP packet and / or frame until the window closes the connection (or exits), or limit passes.
// shortcut: a killed helper (needs administrator rights) leaves its session until reboot; stop old
// ones with QueryAllTraces if it is ever seen.
func runHelper(addr, key string, jobs []string, limit time.Duration) error {
	udp, frames := slices.Contains(jobs, "udp"), slices.Contains(jobs, "frames")
	receive := slices.Contains(jobs, "receive")
	outgoing := slices.Contains(jobs, "send")
	if !udp && !frames && !receive && !outgoing {
		return errors.New("etw: the helper was given nothing to record")
	}
	conn, err := dialWindow(addr, key)
	if err != nil {
		return err
	}
	defer conn.Close()
	cap := helperCap
	if outgoing && !frames && !udp {
		cap = 181 * time.Minute // The three-hour monitor only requests byte counters.
	}
	ctx, cancel := context.WithTimeout(context.Background(), min(limit, cap))
	defer cancel()
	go func() { // the window never writes again: a read returns when it closes the connection or dies
		conn.Read(make([]byte, 1))
		cancel()
	}()

	w := bufio.NewWriter(conn)
	enc := json.NewEncoder(w)
	var mu sync.Mutex
	mu.Lock() // Keep events behind the ready line, even if the buffer fills.
	send := func(l line) {
		mu.Lock()
		enc.Encode(l)
		mu.Unlock()
	}
	var h Handlers
	if udp {
		h.Packet = func(p Packet) {
			if p.Remote.Addr().IsGlobalUnicast() { // multicast, loopback, link-local: never a server
				send(line{U: &p})
			}
		}
	}
	if frames {
		h.Frame = func(f Frame) { send(line{F: &f}) }
	}
	var totals, sent receiveTotals
	if receive {
		totals = make(receiveTotals)
		h.Receive = func(r Traffic) { mu.Lock(); totals.add(r); mu.Unlock() }
	}
	if outgoing {
		sent = make(receiveTotals)
		h.Send = func(r Traffic) { mu.Lock(); sent.add(r); mu.Unlock() }
	}
	s, err := Start(sessionName(), h)
	if err != nil {
		mu.Unlock()
		return err
	}
	defer s.Stop()
	_, err = conn.Write([]byte("ready\n"))
	mu.Unlock()
	if err != nil {
		return err
	}
	flush := time.NewTicker(200 * time.Millisecond)
	defer flush.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.done: // the session was stopped from outside: close the connection so the window notices
			return errors.New("etw: the recording session ended")
		case <-flush.C:
			mu.Lock()
			for bucket, n := range totals {
				r := Traffic{Time: bucket.time, PID: bucket.pid, Bytes: n}
				enc.Encode(line{R: &r})
			}
			clear(totals)
			for bucket, n := range sent {
				r := Traffic{Time: bucket.time, PID: bucket.pid, Bytes: n}
				enc.Encode(line{S: &r})
			}
			clear(sent)
			err := w.Flush()
			mu.Unlock()
			if err != nil {
				return nil
			}
		}
	}
}

type receiveBucket struct {
	time time.Time
	pid  uint32
}

// Bound both the transport and memory cost under heavy transfers. An
// overflow marker invalidates the run instead of manufacturing a zero.
type receiveTotals map[receiveBucket]int64

func (t receiveTotals) add(r Traffic) {
	b := receiveBucket{r.Time.Truncate(100 * time.Millisecond), r.PID}
	if _, ok := t[b]; !ok && len(t) >= 4096 {
		t[receiveBucket{}] = -1
		return
	}
	t[b] += r.Bytes
}

// sessionName is per process, so a second whynet (or a leftover helper) gets its own session.
func sessionName() string { return "whynet-etw-" + strconv.Itoa(os.Getpid()) }
