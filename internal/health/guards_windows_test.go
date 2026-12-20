package health

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestActiveWithoutGateway(t *testing.T) {
	c := checker{ctx: t.Context(), start: time.Now().Add(-time.Minute), adapters: []probe.Adapter{{Kind: "cable", Name: "Ethernet", Mbps: 1000, IPv4: []string{"192.168.10.8"}}}, local: func() probe.Local { return probe.Local{Facts: map[string]string{"local.net": "none"}} }}
	c.active = pathInfo{adapter: &c.adapters[0], fallback: true}
	s := probe.Step{Facts: map[string]string{}, Evidence: map[string]any{}}
	c.adapter(&s)
	c.address(&s)
	rs, _ := rules.LoadHealth()
	findings := rules.MatchAll(rs, s.Facts)
	if len(findings) == 0 || findings[0].ID != "health_no_gateway" {
		t.Fatalf("facts %v, findings %v", s.Facts, findings)
	}
}

func TestProxyPreconditions(t *testing.T) {
	res := Result{Steps: []probe.Step{{ID: "health_proxy", Facts: map[string]string{"health.proxy": "dead", "health.proxy_server": "old.test:80"}}}}
	p := MakePlan(&res, []string{"proxy_off"})
	if stateMatchesAction(fixState{Value: "1", Target: "new.test:80"}, *p.Undo[0]) || !stateMatchesAction(fixState{Value: "1", Target: "old.test:80"}, *p.Undo[0]) {
		t.Fatal("proxy identity not checked")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if proxyState(ctx, []string{"127.0.0.1:8080"}) != "unknown" || pacState(ctx, "https://127.0.0.1/config.pac") != "unknown" {
		t.Fatal("cancellation classified as proxy failure")
	}
}

func TestUndoRequiresShownJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	e1 := testEntry(Action{ID: "proxy_enable", Value: "0"}, "1")
	e2 := testEntry(Action{ID: "tcp_global", Value: "rss=enabled"}, "rss=disabled")
	if err := writeUndo(path, []undoEntry{e1}); err != nil {
		t.Fatal(err)
	}
	shown, err := readUndo(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeUndo(path, []undoEntry{e2, e1}); err != nil {
		t.Fatal(err)
	}
	outs, _, issues := executeBatch(path, Plan{Journal: journalVersion(shown)}, true, fixSession{}, nil, true, nil, nil)
	if len(issues) != 1 || len(outs) != 0 {
		t.Fatalf("stale confirmation: %v %v", issues, outs)
	}
}

func TestLockBlocksAllActions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "undo.json")
	unlock, err := lockUndo(p)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	plan := Plan{Actions: []Action{{ID: "dhcp_renew", Adapter: "fake"}, {ID: "flush_dns"}}}
	outs, _, issues := executeBatch(p, plan, false, fixSession{}, nil, true, nil, nil)
	if len(issues) != 1 || len(outs) != 0 {
		t.Fatalf("locked journal: %v %v", issues, outs)
	}
}

// journalStates stands in for the registry and the services: the current value of each setting.
type journalStates map[string]fixState

// eligible follows undoEligibility for the settings that are not hosts, without touching the system.
func (j journalStates) eligible(e undoEntry) (string, error) {
	if e.pendingLive() {
		return "", errors.New("a process handling this change may still be running")
	}
	if e.Manual != "" {
		return "", errors.New(e.Manual)
	}
	return settingUndo(e, j[fixKey(e.Undo)])
}

// undoSession puts every entry back without a real change.
func undoSession() fixSession {
	var last fixRequest
	return fixSession{prepare: func(r fixRequest) (fixPrepared, error) {
		last = r
		e := *r.Undo
		return fixPrepared{Entry: &e}, nil
	}, commit: func() (fixResult, error) {
		return fixResult{Outcome: Outcome{Action: last.Action, OK: true}, Observed: "before"}, nil
	}}
}

var (
	proxyFix = Action{ID: "proxy_enable", Value: "0"}
	rssFix   = Action{ID: "tcp_global", Value: "rss=enabled"}
	thirdVal = fixState{Value: "1", Target: "someone.else:8080"} // neither whynet's value nor the old one
)

func writeJournal(t *testing.T, entries ...undoEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "undo.json")
	if err := writeUndo(path, entries); err != nil {
		t.Fatal(err)
	}
	return path
}

func fileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A fixed setting that someone else changed later is no reason for a warning, and the entry stays:
// a VPN client that puts the old value back on exit makes the undo possible again.
func TestSettledUndoEntryIsSilentAndKept(t *testing.T) {
	entry := testEntry(proxyFix, "1")
	path := writeJournal(t, entry)
	saved := fileBytes(t, path)
	states := journalStates{fixKey(proxyFix): thirdVal}
	actions, issues, available, _ := inspectUndo(path, states.eligible)
	if len(issues) != 0 || available || len(actions) != 1 {
		t.Fatalf("a changed setting: actions %v, issues %+v, available %t", actions, issues, available)
	}
	if !bytes.Equal(fileBytes(t, path), saved) {
		t.Error("a check wrote the journal")
	}
	states[fixKey(proxyFix)] = entry.After
	if _, issues, available, _ = inspectUndo(path, states.eligible); len(issues) != 0 || !available {
		t.Errorf("whynet's value is back: issues %+v, available %t", issues, available)
	}
}

func TestUnsettledUndoEntriesAreReported(t *testing.T) {
	states := journalStates{fixKey(proxyFix): thirdVal}
	pending := testEntry(proxyFix, "1")
	pending.Pending = "fix" // its writer is gone (no owner)
	manual := testEntry(proxyFix, "1")
	manual.Manual = "hosts changed during replacement"
	for name, e := range map[string]undoEntry{"pending": pending, "conflict": manual} {
		if _, issues, _, _ := inspectUndo(writeJournal(t, e), states.eligible); len(issues) != 1 {
			t.Errorf("%s: issues %+v", name, issues)
		}
	}
	legacy := filepath.Join(t.TempDir(), "undo.json")
	os.WriteFile(legacy, []byte(`{"saved":"2026-11-17T17:41:00Z","actions":[{"id":"proxy_enable","value":"1"}]}`), 0o600)
	if _, issues, _, _ := inspectUndo(legacy, journalStates{fixKey(proxyFix): {Value: "0"}}.eligible); len(issues) != 1 || issues[0].Reason != UndoLegacyUnknown {
		t.Errorf("0.7.0 entry: issues %+v", issues)
	}
	damaged := filepath.Join(t.TempDir(), "undo.json")
	os.WriteFile(damaged, []byte(`{"saved":`), 0o600)
	if _, issues, _, _ := inspectUndo(damaged, states.eligible); len(issues) != 1 {
		t.Errorf("damaged journal: issues %+v", issues)
	}
}

// The person's undo restores what it can and drops what someone else has overwritten, with the reason, once.
func TestUndoBatchDropsOverwrittenSettingOnce(t *testing.T) {
	rss := testEntry(rssFix, "rss=disabled")
	proxy := testEntry(proxyFix, "1")
	path := writeJournal(t, rss, proxy) // newest first
	states := journalStates{fixKey(rssFix): fixState{Value: "rss=other"}, fixKey(proxyFix): proxy.After}
	outs, _, issues := executeBatch(path, Plan{}, true, undoSession(), nil, true, states.eligible, nil)
	if len(outs) != 2 || outs[0].OK || outs[0].Error != UndoOverwritten || !outs[1].OK || len(issues) != 1 || issues[0].Reason != UndoOverwritten {
		t.Fatalf("undo: %+v, %+v", outs, issues)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the journal stays: %v", err)
	}
	if _, issues, available, _ := inspectUndo(path, states.eligible); len(issues) != 0 || available {
		t.Errorf("after the undo: issues %+v, available %t", issues, available)
	}
	// An older change to the same setting decides when the newest one is overwritten.
	older := testEntry(proxyFix, "1")
	newer := undoEntry{Action: Action{ID: "proxy_enable", Value: "1"}, Undo: Action{ID: "proxy_enable", Value: "0"},
		Before: fixState{Value: "0"}, After: fixState{Value: "1"}}
	path = writeJournal(t, newer, older)
	states = journalStates{fixKey(proxyFix): older.After}
	if _, issues, available, _ := inspectUndo(path, states.eligible); len(issues) != 0 || !available {
		t.Errorf("an older entry behind an overwritten one: issues %+v, available %t", issues, available)
	}
}

// What whynet cannot judge stays in the file, with the older entries of the same setting behind it.
func TestUndoNeverDropsWhatItCannotJudge(t *testing.T) {
	older := testEntry(proxyFix, "1")
	pending := testEntry(proxyFix, "1")
	pending.Pending = "fix"
	manual := testEntry(proxyFix, "1")
	manual.Manual = "hosts changed during replacement"
	states := journalStates{fixKey(proxyFix): thirdVal}
	readErr := func(undoEntry) (string, error) { return "", errors.New("access denied") }
	legacyPath := filepath.Join(t.TempDir(), "undo.json")
	os.WriteFile(legacyPath, []byte(`{"saved":"2026-11-17T17:41:00Z","actions":[{"id":"proxy_enable","value":"1"}]}`), 0o600)
	for name, tc := range map[string]struct {
		path     string
		eligible func(undoEntry) (string, error)
	}{
		"pending":    {writeJournal(t, pending, older), states.eligible},
		"conflict":   {writeJournal(t, manual, older), states.eligible},
		"0.7.0":      {legacyPath, journalStates{fixKey(proxyFix): {Value: "0"}}.eligible},
		"read error": {writeJournal(t, testEntry(proxyFix, "1"), older), readErr},
	} {
		t.Run(name, func(t *testing.T) {
			saved := fileBytes(t, tc.path)
			outs, _, issues := executeBatch(tc.path, Plan{}, true, undoSession(), nil, true, tc.eligible, nil)
			if len(outs) == 0 || outs[0].OK || len(issues) == 0 || !bytes.Equal(fileBytes(t, tc.path), saved) {
				t.Errorf("outs %+v, issues %+v, journal changed %t", outs, issues, !bytes.Equal(fileBytes(t, tc.path), saved))
			}
			for _, o := range outs[1:] {
				if o.OK {
					t.Errorf("an older entry behind the unjudged one was undone: %+v", o)
				}
			}
		})
	}
}

// A drop whose journal write fails is reported, and the file stays as it was.
func TestFailedDropLeavesTheJournal(t *testing.T) {
	path := writeJournal(t, testEntry(proxyFix, "1"))
	saved := fileBytes(t, path)
	states := journalStates{fixKey(proxyFix): thirdVal}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	outs, _, issues := executeBatch(path, Plan{}, true, undoSession(), nil, true, states.eligible, nil)
	windows.CloseHandle(h)
	if len(outs) != 1 || outs[0].OK || len(issues) < 2 || !bytes.Equal(fileBytes(t, path), saved) {
		t.Errorf("outs %+v, issues %+v", outs, issues)
	}
}

// Only an undo drops entries: a fix batch next to an overwritten entry keeps it.
func TestFixBatchKeepsOverwrittenEntry(t *testing.T) {
	old := testEntry(proxyFix, "1")
	path := writeJournal(t, old)
	fresh := testEntry(rssFix, "rss=disabled")
	s := fixSession{prepare: func(fixRequest) (fixPrepared, error) { return fixPrepared{Entry: &fresh}, nil },
		commit: func() (fixResult, error) {
			return fixResult{Outcome: Outcome{Action: rssFix, OK: true}, Observed: "after"}, nil
		}}
	states := journalStates{fixKey(proxyFix): thirdVal}
	if outs, _, _ := executeBatch(path, Plan{Actions: []Action{rssFix}}, false, s, nil, true, states.eligible, nil); len(outs) != 1 || !outs[0].OK {
		t.Fatalf("fix: %+v", outs)
	}
	entries, err := readUndo(path)
	if err != nil || len(entries) != 2 || !entries[1].Undo.Equal(old.Undo) {
		t.Errorf("the journal after a fix: %+v, %v", entries, err)
	}
}

// After a reboot W32Time has another process: no warning, and the undo still refuses to stop that process.
func TestW32TimeEntryOfAnotherProcessIsSilent(t *testing.T) {
	e := undoEntry{Action: Action{ID: "time_resync"}, Undo: Action{ID: "service_stop", Value: "W32Time"},
		Before: fixState{Value: "stopped"}, After: fixState{Value: "running", Target: "123:456"}}
	path := writeJournal(t, e)
	now := fixState{Value: "running", Target: "123:789"}
	states := journalStates{"W32Time": now}
	if _, issues, available, _ := inspectUndo(path, states.eligible); len(issues) != 0 || available {
		t.Errorf("issues %+v, available %t", issues, available)
	}
	if _, err := settingUndo(e, now); err == nil {
		t.Error("a different W32Time process could be stopped")
	}
}
