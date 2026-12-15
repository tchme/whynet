package health

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func testEntry(a Action, alternate string) undoEntry {
	undo := a
	undo.Value = alternate
	return undoEntry{Action: a, Undo: undo, Before: fixState{Value: alternate}, After: fixState{Value: a.Value}}
}

func TestJournalPrecedesMutationAndPreservesPendingOnLostReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	a := Action{ID: "proxy_enable", Value: "0"}
	second := Action{ID: "flush_dns"}
	entry := testEntry(a, "1")
	owner, err := currentFixOwner()
	if err != nil {
		t.Fatal(err)
	}
	entry.Owner = owner
	seen := 0
	s := fixSession{prepare: func(r fixRequest) (fixPrepared, error) {
		seen++
		return fixPrepared{Entry: &entry}, nil
	}, commit: func() (fixResult, error) {
		entries, err := readUndo(path)
		if err != nil || len(entries) != 1 || entries[0].Pending != "fix" || entries[0].Owner != owner || !entries[0].Undo.Equal(entry.Undo) {
			t.Fatalf("mutation was acknowledged without a durable record: %+v, %v", entries, err)
		}
		return fixResult{}, io.ErrUnexpectedEOF
	}}
	outs, _, issues := executeBatch(path, Plan{Actions: []Action{a, second}}, false, s, nil, true, undoEligibility, nil)
	entries, err := readUndo(path)
	if err != nil || len(entries) != 1 || entries[0].Pending != "fix" || !entries[0].Owner.live() || seen != 1 || len(issues) != 1 || len(outs) != 2 || outs[0].OK || outs[1].OK {
		t.Fatalf("lost reply: entries=%+v, err=%v, seen=%d, issues=%+v, outcomes=%+v", entries, err, seen, issues, outs)
	}
	outs, _, issues = executeBatch(path, Plan{}, true, s, nil, true, undoEligibility, nil)
	if len(issues) == 0 || seen != 1 || len(outs) > 0 && outs[0].OK {
		t.Fatalf("undo ran while the original writer was alive: %+v, %+v", outs, issues)
	}
}

func TestUndoJournalDoesNotWriteOverCorruptionOrAnotherWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	a := Action{ID: "proxy_enable", Value: "0"}
	entry := testEntry(a, "1")
	const damaged = `{"saved":`
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	s := fixSession{prepare: func(fixRequest) (fixPrepared, error) {
		return fixPrepared{Entry: &entry}, nil
	}, commit: func() (fixResult, error) {
		t.Fatal("operation reached a commit without durable preparation")
		return fixResult{}, nil
	}}
	run := func() []UndoIssue {
		_, _, issues := executeBatch(path, Plan{Actions: []Action{a}}, false, s, nil, true, nil, nil)
		if len(issues) == 0 {
			t.Fatal("journal failure was not reported")
		}
		return issues
	}
	run()
	if got, _ := os.ReadFile(path); string(got) != damaged {
		t.Errorf("corrupted bytes changed: %q", got)
	}
	if err := writeUndo(path, []undoEntry{entry}); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(path)
	unlock, err := lockUndo(path)
	if err != nil {
		t.Fatal(err)
	}
	run()
	unlock()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	run()
	windows.CloseHandle(h)
	if got, _ := os.ReadFile(path); !bytes.Equal(old, got) {
		t.Error("a second writer or failed replacement changed the journal")
	}
}

func TestUndoJournalBatchesAndPartialRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	proxy := Action{ID: "proxy_enable", Value: "0"}
	dns := Action{ID: "dns_source", Index: 2, Adapter: "test adapter", Value: "dhcp"}
	oldDNS := []string{"192.0.2.8", "192.0.2.9"}
	e1, e2 := testEntry(proxy, "1"), testEntry(dns, "static")
	e2.Undo.Values, e2.Before.Values = oldDNS, oldDNS
	e2.Before.Target, e2.After.Target = "adapter-stable-id", "adapter-stable-id"
	states := map[string]fixState{fixKey(proxy): e1.Before, fixKey(dns): e2.Before}
	known := map[string]undoEntry{fixKey(proxy): e1, fixKey(dns): e2}
	var req fixRequest
	var presented []string
	stopAfterOneDNS := true
	s := fixSession{prepare: func(r fixRequest) (fixPrepared, error) {
		req = r
		e := known[fixKey(r.Action)]
		if r.Undo != nil {
			e = *r.Undo
			e.Partial = r.Action.ID == "dns_source"
		}
		return fixPrepared{Entry: &e}, nil
	}, commit: func() (fixResult, error) {
		key := fixKey(req.Action)
		e := known[key]
		r := fixResult{Outcome: Outcome{Action: req.Action, OK: true}}
		if req.Undo == nil {
			states[key], r.Observed = e.After, "after"
			return r, nil
		}
		presented = append(presented, key)
		if req.Action.ID == "dns_source" && stopAfterOneDNS {
			stopAfterOneDNS = false
			partial := e.Before
			partial.Values = partial.Values[:1]
			states[key] = partial
			r.Outcome.OK, r.Outcome.Error, r.Observed = false, "second server rejected", "partial"
			return r, nil
		}
		states[key], r.Observed = e.Before, "before"
		return r, nil
	}}
	eligible := func(e undoEntry) (string, error) { return observe(e, states[fixKey(e.Undo)], nil), nil }
	for _, a := range []Action{proxy, dns} {
		outs, _, issues := executeBatch(path, Plan{Actions: []Action{a}}, false, s, nil, true, eligible, nil)
		if len(issues) != 0 || len(outs) != 1 || !outs[0].OK {
			t.Fatalf("fix: %+v, %+v", outs, issues)
		}
	}
	outs, _, _ := executeBatch(path, Plan{}, true, s, nil, true, eligible, nil)
	entries, err := readUndo(path)
	if err != nil || len(outs) != 2 || outs[0].OK || !outs[1].OK || !slices.Equal(presented, []string{fixKey(dns), fixKey(proxy)}) ||
		len(entries) != 1 || !partialDNS(entries[0], states[fixKey(dns)]) || !slices.Equal(entries[0].Undo.Values, oldDNS) {
		t.Fatalf("partial undo: %+v, saved %+v, calls %v, err %v", outs, entries, presented, err)
	}
	outs, _, _ = executeBatch(path, Plan{}, true, s, nil, true, eligible, nil)
	if len(outs) != 1 || !outs[0].OK || !slices.Equal(states[fixKey(dns)].Values, oldDNS) {
		t.Fatalf("partial undo retry: %+v, values %v", outs, states[fixKey(dns)].Values)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("final journal did not disappear: %v", err)
	}
}

func TestLegacyUndoKeepsUnknownChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	// The journal written by 0.7.0 stored inverse commands only.
	legacy := []byte(`{"saved":"2026-11-17T17:41:00Z","actions":[{"id":"winhttp_set","value":"127.0.0.1:8080","values":["<local>;example.com"]}]}`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := readUndo(path)
	if err != nil || len(entries) != 1 || !entries[0].Legacy {
		t.Fatalf("legacy read: %+v, %v", entries, err)
	}
	entry := entries[0]
	state := fixState{Value: entry.Undo.Value, Values: []string{"<local>;changed.example"}}
	eligible := func(e undoEntry) (string, error) { return settingUndo(e, state) }
	outs, _, issues := executeBatch(path, Plan{}, true, fixSession{}, nil, true, eligible, nil)
	if len(outs) != 1 || outs[0].OK || len(issues) != 1 {
		t.Fatalf("legacy overwrote a newer setting: %+v, %+v", outs, issues)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(legacy, got) {
		t.Fatal("unknown legacy bytes were rewritten")
	}
	state.Values = entry.Undo.Values
	outs, _, _ = executeBatch(path, Plan{}, true, fixSession{}, nil, true, eligible, nil)
	if len(outs) != 1 || !outs[0].OK || !outs[0].Already {
		t.Fatalf("exact already-restored value was not recognized: %+v", outs)
	}
}

func TestDeclinedAdminKeepsCompletedUserChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	proxy := Action{ID: "proxy_enable", Value: "0"}
	admin := Action{ID: "tcp_global", Value: "rss=enabled"}
	entry := testEntry(proxy, "1")
	s := fixSession{prepare: func(req fixRequest) (fixPrepared, error) {
		if !req.Action.Equal(proxy) {
			t.Fatalf("elevated action passed to the user session: %+v", req.Action)
		}
		return fixPrepared{Entry: &entry}, nil
	}, commit: func() (fixResult, error) {
		return fixResult{Observed: "after", Outcome: Outcome{Action: proxy, OK: true}}, nil
	}}
	prompts := 0
	elevate := func() (fixSession, error) { prompts++; return fixSession{}, ErrDeclined }
	var indexes []int
	outs, declined, issues := executeBatch(path, Plan{Actions: []Action{proxy, admin, admin}}, false, s, elevate, false, nil,
		func(i int, _ Outcome) { indexes = append(indexes, i) })
	entries, err := readUndo(path)
	if err != nil || len(entries) != 1 || !entries[0].Undo.Equal(entry.Undo) || entries[0].Pending != "" || len(issues) != 0 || !declined || prompts != 1 ||
		len(outs) != 3 || !outs[0].OK || outs[1].OK || outs[2].OK || !slices.Equal(indexes, []int{0, 1, 2}) {
		t.Fatalf("UAC refusal: outs=%+v, declined=%v, issues=%+v, journal=%+v (%v), prompts=%d, indexes=%v", outs, declined, issues, entries, err, prompts, indexes)
	}
}

func TestTimeServiceUndoRetainsConfirmedStartAfterResyncFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undo.json")
	a := Action{ID: "time_resync"}
	e := undoEntry{Action: a, Undo: Action{ID: "service_stop", Value: "W32Time"}, Before: fixState{Value: "stopped"}, After: fixState{Value: "running"}}
	s := fixSession{prepare: func(fixRequest) (fixPrepared, error) {
		return fixPrepared{Entry: &e}, nil
	}, commit: func() (fixResult, error) {
		return fixResult{Observed: "after", StartKnown: true, Started: true, ServiceInstance: "123:456", Outcome: Outcome{Action: a, Error: "resync failed"}}, nil
	}}
	outs, _, _ := executeBatch(path, Plan{Actions: []Action{a}}, false, s, nil, true, nil, nil)
	entries, err := readUndo(path)
	if err != nil || len(outs) != 1 || outs[0].OK || len(entries) != 1 || entries[0].After.Target != "123:456" {
		t.Fatalf("W32Time effect was lost: %+v, %+v, %v", outs, entries, err)
	}
	if _, err := settingUndo(entries[0], fixState{Value: "running", Target: "123:789"}); err == nil {
		t.Error("a different W32Time process could be stopped")
	}
}

func TestFixHelperNeverAppliesBeforeAcknowledgement(t *testing.T) {
	for _, action := range []string{"disconnect", "approve"} {
		t.Run(action, func(t *testing.T) {
			client, helper := net.Pipe()
			defer client.Close()
			defer helper.Close()
			client.SetDeadline(time.Now().Add(time.Second))
			a := Action{ID: "flush_arp"}
			committed := make(chan struct{}, 1)
			exit := make(chan error, 1)
			go func() {
				exit <- serveFix(bufio.NewReadWriter(bufio.NewReader(helper), bufio.NewWriter(helper)), func(fixRequest) (fixPrepared, fixWork) {
					return fixPrepared{}, func() fixResult {
						committed <- struct{}{}
						return fixResult{Outcome: Outcome{Action: a, OK: true}}
					}
				})
			}()
			enc, dec := json.NewEncoder(client), json.NewDecoder(client)
			var prep fixPrepared
			if err := enc.Encode(fixRequest{Action: a}); err != nil {
				t.Fatal(err)
			}
			if err := dec.Decode(&prep); err != nil {
				t.Fatal(err)
			}
			if action == "approve" {
				var r fixResult
				if err := enc.Encode(true); err != nil {
					t.Fatal(err)
				}
				if err := dec.Decode(&r); err != nil || !r.Outcome.OK {
					t.Fatalf("approved action: %+v, %v", r, err)
				}
			}
			client.Close()
			<-exit
			if (len(committed) == 1) != (action == "approve") {
				t.Fatal("unexpected commit count")
			}
		})
	}
}

// A window that sends garbage, the wrong type or a cut-off request ends the helper with an error:
// nothing is prepared for a made-up action and no work runs.
func TestFixHelperSurvivesMalformedInput(t *testing.T) {
	valid := `{"Action":{"ID":"flush_arp"}}` + "\n"
	for name, input := range map[string]string{
		"garbage":           "\x00\xff not json at all\n",
		"wrong type":        `{"Action":"flush_arp"}` + "\n",
		"not an object":     "[1,2,3]\n",
		"cut-off request":   `{"Action":{"ID":"flush_a`,
		"approval not bool": valid + `"yes"` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			client, helper := net.Pipe()
			defer helper.Close()
			go io.Copy(io.Discard, client) // the helper's answers, so its writes do not block
			go func() {
				client.Write([]byte(input))
				time.Sleep(100 * time.Millisecond) // the helper judges the input before the line drops
				client.Close()
			}()
			prepared, ran := 0, 0
			done := make(chan error, 1)
			go func() {
				done <- serveFix(bufio.NewReadWriter(bufio.NewReader(helper), bufio.NewWriter(helper)), func(req fixRequest) (fixPrepared, fixWork) {
					prepared++
					if req.Action.ID != "flush_arp" {
						t.Errorf("prepared a made-up action %+v", req.Action)
					}
					return fixPrepared{}, func() fixResult { ran++; return fixResult{} }
				})
			}()
			select {
			case err := <-done:
				if err == nil || errors.Is(err, io.ErrClosedPipe) { // a closed pipe would mean it was not the input that failed
					t.Errorf("malformed input: error %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the helper hangs on malformed input")
			}
			if ran != 0 {
				t.Errorf("work ran %d times", ran)
			}
			if name != "approval not bool" && prepared != 0 {
				t.Errorf("prepared %d requests from broken input", prepared)
			}
		})
	}
}

func TestHostsReplacementBackupAndPartialUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	first, second := "192.0.2.1 a.example", "192.0.2.2 b.example"
	original := []byte("\ufeff" + first + "\r\n" + second + "\n# unchanged\xe0")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	act := Action{ID: "hosts_comment", Lines: []string{first, second}}
	p, work := prepareHostsFix(path, fixRequest{Action: act})
	if p.Error != "" || p.Entry == nil || work == nil {
		t.Fatalf("preparation failed: %+v", p)
	}
	if got, _ := os.ReadFile(p.Entry.Backup); !bytes.Equal(got, original) || hostsHash(got) != p.Entry.Before.Value {
		t.Fatal("backup is not a byte-identical copy")
	}
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := work(); got.Outcome.OK {
		t.Fatal("a denied replacement was reported as successful")
	}
	windows.CloseHandle(h)
	if unchanged, _ := os.ReadFile(path); !bytes.Equal(unchanged, original) {
		t.Fatal("failed replacement damaged the active file")
	}
	if got := work(); !got.Outcome.OK || got.Observed != "after" {
		t.Fatalf("replacement failed: %+v", got)
	}
	changed, _ := os.ReadFile(path)
	if !bytes.HasPrefix(changed, []byte("\ufeff"+p.Entry.Marker+first+"\r\n")) || !bytes.HasSuffix(changed, []byte("# unchanged\xe0")) {
		t.Fatalf("replacement lost encoding, line endings or unrelated bytes: %q", changed)
	}
	partial := bytes.Replace(changed, []byte(p.Entry.Marker+first), []byte(first), 1)
	if err := os.WriteFile(path, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	req := fixRequest{Action: p.Entry.Undo, Undo: p.Entry}
	prep, undo := prepareHostsFix(path, req)
	if prep.Error != "" || undo == nil {
		t.Fatalf("partial hosts undo was rejected: %+v", prep)
	}
	conflict := append(bytes.Clone(partial), []byte("\n# added by another editor")...)
	if err := os.WriteFile(path, conflict, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := undo(); got.Outcome.OK || !strings.Contains(got.Outcome.Error, "changed") {
		t.Fatalf("missed conflict before undo: %+v", got)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, conflict) {
		t.Fatal("undo overwrote a newer external edit")
	}
	if err := os.WriteFile(path, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := undo(); !got.Outcome.OK || got.Observed != "before" {
		t.Fatalf("undo did not finish the partially restored file: %+v", got)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, original) {
		t.Fatal("undo did not restore the original bytes")
	}
}

// hostsSession runs the real hosts preparation and replacement on a temporary file.
func hostsSession(path string) fixSession {
	var work fixWork
	return fixSession{prepare: func(r fixRequest) (fixPrepared, error) {
		p, w := prepareHostsFix(path, r)
		work = w
		return p, nil
	}, commit: func() (fixResult, error) { return work(), nil }}
}

func hostsEligible(path string) func(undoEntry) (string, error) {
	return func(e undoEntry) (string, error) {
		b, err := readHostsForFix(path)
		if err != nil {
			return "", err
		}
		_, state, err := hostsUndo(e, b)
		return state, err
	}
}

const (
	hostsFirst  = "192.0.2.1 a.example"
	hostsSecond = "192.0.2.2 b.example"
)

// fixHosts comments out both lines of content in a temporary hosts file and returns the paths.
func fixHosts(t *testing.T, content string) (hosts, journal string) {
	t.Helper()
	dir := t.TempDir()
	hosts, journal = filepath.Join(dir, "hosts"), filepath.Join(dir, "undo.json")
	if err := os.WriteFile(hosts, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := Plan{Actions: []Action{{ID: "hosts_comment", Lines: []string{hostsFirst, hostsSecond}}}}
	if outs, _, issues := executeBatch(journal, plan, false, hostsSession(hosts), nil, true, nil, nil); len(outs) != 1 || !outs[0].OK || len(issues) != 0 {
		t.Fatalf("fix: %+v, %+v", outs, issues)
	}
	return hosts, journal
}

// Another program edits the file after the fix: the undo gives our lines back and leaves every other
// byte alone (the byte order mark and the line endings too).
func TestHostsUndoKeepsForeignLines(t *testing.T) {
	original := "\ufeff# top\r\n" + hostsFirst + "\r\n" + hostsSecond + "\r\n# note\r\n"
	hosts, journal := fixHosts(t, original)
	changed, _ := os.ReadFile(hosts)
	foreign := strings.Replace(string(changed), "# note", "# note, edited", 1) + "10.0.0.5 foreign.example"
	if err := os.WriteFile(hosts, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	outs, _, issues := executeBatch(journal, Plan{}, true, hostsSession(hosts), nil, true, hostsEligible(hosts), nil)
	want := "\ufeff# top\r\n" + hostsFirst + "\r\n" + hostsSecond + "\r\n# note, edited\r\n10.0.0.5 foreign.example"
	if got, _ := os.ReadFile(hosts); string(got) != want {
		t.Fatalf("hosts after the undo: %q, want %q", got, want)
	}
	if len(outs) != 1 || !outs[0].OK || outs[0].Missing != 0 || len(issues) != 0 {
		t.Fatalf("undo: %+v, %+v", outs, issues)
	}
	if backup, _ := os.ReadFile(outs[0].Backup); string(backup) != foreign {
		t.Errorf("the verified backup is not the file before the undo: %q", backup)
	}
	if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the journal stays after a full undo: %v", err)
	}
}

// Someone deleted one of the commented lines: the other one is restored, and the count says so.
func TestHostsUndoWithDeletedLines(t *testing.T) {
	hosts, journal := fixHosts(t, hostsFirst+"\r\n"+hostsSecond+"\r\n# note\r\n")
	changed, _ := os.ReadFile(hosts)
	var kept []string
	for _, l := range strings.SplitAfter(string(changed), "\n") {
		if !strings.HasSuffix(strings.TrimRight(l, "\r\n"), hostsSecond) {
			kept = append(kept, l)
		}
	}
	if err := os.WriteFile(hosts, []byte(strings.Join(kept, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	outs, _, issues := executeBatch(journal, Plan{}, true, hostsSession(hosts), nil, true, hostsEligible(hosts), nil)
	if got, _ := os.ReadFile(hosts); string(got) != hostsFirst+"\r\n# note\r\n" {
		t.Errorf("hosts after the undo: %q", got)
	}
	if len(outs) != 1 || !outs[0].OK || outs[0].Missing != 1 || len(issues) != 0 {
		t.Fatalf("undo: %+v, %+v", outs, issues)
	}
}

func TestHostsUndoStates(t *testing.T) {
	hosts, journal := fixHosts(t, hostsFirst+"\r\n"+hostsSecond+"\r\n")
	entries, err := readUndo(journal)
	if err != nil || len(entries) != 1 {
		t.Fatalf("journal: %+v, %v", entries, err)
	}
	e := entries[0]
	marked, _ := os.ReadFile(hosts)
	otherMark := "# [whynet 2026-01-01-ABCDEFGHIJKLMNOPQRST] "
	for _, tc := range []struct {
		name, file, state string
		overwritten       bool
	}{
		{"our marks and a foreign line", string(marked) + "10.0.0.5 foreign.example\r\n", "after", false},
		{"turned back on by hand", hostsFirst + "\r\n" + hostsSecond + "\r\n10.0.0.5 foreign.example\r\n", "before", false},
		{"nothing of ours is left", "10.0.0.5 foreign.example\r\n", "", true},
		{"another fix's mark is not ours", otherMark + hostsFirst + "\r\n" + otherMark + hostsSecond + "\r\n", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, state, err := hostsUndo(e, []byte(tc.file))
			if errors.Is(err, errOverwritten) != tc.overwritten || tc.overwritten != (err != nil) || state != tc.state {
				t.Fatalf("state %q, error %v", state, err)
			}
			if tc.state == "after" {
				if want := strings.ReplaceAll(tc.file, e.Marker, ""); string(out) != want {
					t.Errorf("out %q, want %q", out, want)
				}
			}
			if tc.state == "before" && string(out) != tc.file {
				t.Errorf("the file was changed: %q", out)
			}
		})
	}
	// Only the entry's own mark on its own lines: a marked line of another text stays as it is.
	file := string(marked) + e.Marker + "192.0.2.9 other.example\r\n" + otherMark + hostsFirst + "\r\n"
	out, state, err := hostsUndo(e, []byte(file))
	if err != nil || state != "after" || !strings.Contains(string(out), e.Marker+"192.0.2.9 other.example\r\n") || !strings.Contains(string(out), otherMark+hostsFirst+"\r\n") {
		t.Errorf("a line that is not ours was touched: %q, %q, %v", out, state, err)
	}
	// The journal is writable by the user and the helper is elevated: a forged mark switches nothing on.
	for _, mark := range []string{"# ", "", "# [whynet 2026-11-17] ", "# [whynet 2026-11-17-short] ", "# [whynet 2026-11-17-abcdefghijklmnopqrstuvwxyz] ", e.Marker + "x"} {
		forged := e
		forged.Marker = mark
		file := "# a comment\r\n# " + hostsFirst + "\r\n" + mark + hostsSecond + "\r\n"
		if mark == "" { // 0.7.0 style, with no mark of its own: the whole file has to match
			if _, _, err := hostsUndo(forged, []byte(file)); err == nil || errors.Is(err, errOverwritten) {
				t.Errorf("an entry with no mark: %v", err)
			}
			continue
		}
		if out, _, err := hostsUndo(forged, []byte(file)); err == nil || errors.Is(err, errOverwritten) || out != nil {
			t.Errorf("forged mark %q: %q, %v", mark, out, err)
		}
	}
}

// The journal as 1.1.1 writes it (a hosts entry with its marker and a proxy entry) works with the new
// undo; an entry converted from 0.7.0 (no marker) still needs the whole file to match.
func TestJournalFrom111(t *testing.T) {
	const marker = "# [whynet 2026-11-17-7K3Q2ZP5NBXWLDRH4FYTMEJVAC] "
	before := "# top\r\n" + hostsFirst + "\r\n" + hostsSecond + "\r\n"
	after := "# top\r\n" + marker + hostsFirst + "\r\n" + marker + hostsSecond + "\r\n"
	dir := t.TempDir()
	hosts, journal := filepath.Join(dir, "hosts"), filepath.Join(dir, "undo.json")
	raw := fmt.Sprintf(`{
  "version": 1,
  "saved": "2026-11-17T20:15:00.123456+03:00",
  "entries": [
    {
      "action": {"id": "proxy_enable", "value": "0"},
      "undo": {"expected_proxy": "127.0.0.1:12334", "id": "proxy_enable", "value": "1"},
      "before": {"value": "1", "target": "127.0.0.1:12334", "kind": 4},
      "after": {"value": "0", "target": "127.0.0.1:12334", "kind": 4},
      "owner": {"pid": 1234, "created": 1}
    },
    {
      "action": {"id": "hosts_comment", "lines": ["%s", "%s"]},
      "undo": {"id": "hosts_uncomment", "lines": ["%s", "%s"]},
      "before": {"value": "%s"},
      "after": {"value": "%s"},
      "backup": "C:\\Windows\\System32\\drivers\\etc\\hosts.whynet-2026-11-17-123",
      "marker": "%s"
    }
  ]
}`, hostsFirst, hostsSecond, hostsFirst, hostsSecond, hostsHash([]byte(before)), hostsHash([]byte(after)), marker)
	if err := os.WriteFile(journal, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hosts, []byte(after+"10.0.0.5 foreign.example\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := hostsSession(hosts)
	var last fixRequest
	s := fixSession{prepare: func(r fixRequest) (fixPrepared, error) {
		last = r
		if fixKey(r.Action) == "hosts" {
			return host.prepare(r)
		}
		e := *r.Undo
		return fixPrepared{Entry: &e}, nil
	}, commit: func() (fixResult, error) {
		if fixKey(last.Action) != "hosts" {
			return fixResult{Outcome: Outcome{Action: last.Action, OK: true}, Observed: "before"}, nil
		}
		return host.commit()
	}}
	eligible := func(e undoEntry) (string, error) {
		if fixKey(e.Undo) == "hosts" {
			return hostsEligible(hosts)(e)
		}
		return settingUndo(e, e.After)
	}
	outs, _, issues := executeBatch(journal, Plan{}, true, s, nil, true, eligible, nil)
	if len(outs) != 2 || !outs[0].OK || !outs[1].OK || len(issues) != 0 {
		t.Fatalf("undo of a 1.1.1 journal: %+v, %+v", outs, issues)
	}
	if got, _ := os.ReadFile(hosts); string(got) != before+"10.0.0.5 foreign.example\r\n" {
		t.Errorf("hosts: %q", got)
	}
	if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the journal stays: %v", err)
	}

	// 0.7.0 marked the lines with a date only; 1.x kept that entry without a marker.
	old := undoEntry{Action: Action{ID: "hosts_comment", Lines: []string{hostsFirst}}, Undo: Action{ID: "hosts_uncomment", Lines: []string{hostsFirst}},
		Before: fixState{Value: hostsHash([]byte(hostsFirst + "\r\n"))}, After: fixState{Value: "x"}}
	commented := "# [whynet 2026-11-17] " + hostsFirst + "\r\n"
	if _, state, err := hostsUndo(old, []byte(commented)); err != nil || state != "after" {
		t.Errorf("a 0.7.0 entry on an untouched file: %q, %v", state, err)
	}
	if out, _, err := hostsUndo(old, []byte(commented+"10.0.0.5 foreign.example\r\n")); err == nil || errors.Is(err, errOverwritten) || out != nil {
		t.Errorf("a 0.7.0 entry on a changed file must stay refused and kept: %q, %v", out, err)
	}
}

// The reply is lost after the replacement, in a file that holds foreign lines: the next undo sees
// the finished state and drops the entry instead of leaving a pending one for good.
func TestInterruptedHostsUndoRecovers(t *testing.T) {
	hosts, journal := fixHosts(t, hostsFirst+"\r\n"+hostsSecond+"\r\n")
	changed, _ := os.ReadFile(hosts)
	if err := os.WriteFile(hosts, append(changed, "10.0.0.5 foreign.example\r\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	host := hostsSession(hosts)
	lost := fixSession{prepare: host.prepare, commit: func() (fixResult, error) {
		host.commit()
		return fixResult{}, io.ErrUnexpectedEOF
	}}
	outs, _, issues := executeBatch(journal, Plan{}, true, lost, nil, true, hostsEligible(hosts), nil)
	entries, err := readUndo(journal)
	if err != nil || len(entries) != 1 || entries[0].Pending != "undo" || len(issues) != 1 || len(outs) != 1 || outs[0].OK {
		t.Fatalf("lost reply: %+v, %v, %+v, %+v", entries, err, issues, outs)
	}
	entries[0].Owner = fixOwner{} // the writer is gone
	if err := writeUndo(journal, entries); err != nil {
		t.Fatal(err)
	}
	outs, _, issues = executeBatch(journal, Plan{}, true, host, nil, true, hostsEligible(hosts), nil)
	if len(outs) != 1 || !outs[0].OK || !outs[0].Already || len(issues) != 0 {
		t.Fatalf("recovery: %+v, %+v", outs, issues)
	}
	if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the journal stays: %v", err)
	}
	if got, _ := os.ReadFile(hosts); string(got) != hostsFirst+"\r\n"+hostsSecond+"\r\n10.0.0.5 foreign.example\r\n" {
		t.Errorf("hosts: %q", got)
	}
}
