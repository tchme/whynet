package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

// QUICFlag starts whynet as the HTTP/3 child: `whynet.exe -quic <ip> <host>`. No window, no admin rights.
const QUICFlag = "-quic"

const quicTimeout = 6 * time.Second // the same as DefaultEnv's

// QUICMain is the child's whole life when args (os.Args[1:]) start with QUICFlag: one attempt, one JSON
// line on stdout. ran is false otherwise, and the caller starts as usual.
func QUICMain(args []string) (ran bool) {
	if len(args) == 0 || args[0] != QUICFlag {
		return false
	}
	// The parent holds our stdin open: it ends when the parent does, however that happens.
	go func() {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(1)
	}()
	time.AfterFunc(2*quicTimeout, func() { os.Exit(1) })
	t := QUICTry{Class: "error", Evidence: map[string]any{"error": "bad arguments"}}
	if addr, host, ok := quicTarget(args[1:]); ok {
		t = QUICAttempt(context.Background(), Env{Dial: (&net.Dialer{}).DialContext, Timeout: quicTimeout}, addr, host)
	}
	json.NewEncoder(os.Stdout).Encode(t)
	return true
}

// quicRun is Env.QUIC on the real network.
func quicRun(ctx context.Context, ip, host string) QUICTry {
	return quicChild(ctx, QUICFlag, ip, host)
}

// quicChild runs a copy of this exe and reads its one line. Anything but a clean answer (a panic in
// the QUIC package, a kill, garbage) is class error: it says nothing about the site.
func quicChild(ctx context.Context, args ...string) QUICTry {
	ctx, cancel := context.WithTimeout(ctx, 2*quicTimeout)
	defer cancel()
	fail := func(err error, more string) QUICTry {
		return QUICTry{Class: "error", Evidence: map[string]any{"error": "child: " + err.Error(), "output": more[:min(len(more), 2<<10)]}}
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(err, "")
	}
	cmd := exec.CommandContext(ctx, exe, args...) // killed when ctx ends
	hideWindow(cmd)
	cmd.WaitDelay = time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(err, "")
	}
	defer stdin.Close()
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
			stderr = string(ee.Stderr)
		}
		return fail(err, stderr)
	}
	var t QUICTry
	if err := json.Unmarshal(out, &t); err != nil || t.Class == "" {
		return fail(errors.New("bad output"), string(out))
	}
	return t
}
