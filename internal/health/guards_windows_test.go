package health

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/rules"
)

func TestActiveWithoutGateway(t *testing.T) {
	c := checker{ctx: t.Context(), start: time.Now().Add(-time.Minute), adapters: []probe.Adapter{{Kind: "cable", Name: "Ethernet", Mbps: 1000, IPv4: []string{"192.168.10.8"}}}, local: func() probe.Local { return probe.Local{Facts: map[string]string{"local.net": "none"}} }}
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
