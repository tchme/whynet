package health

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
)

func refResult(at time.Time, dns, link, host string) *Result {
	a := probe.Adapter{GUID: "private-guid", Kind: "cable", DNS: []string{dns}, Gateways: []string{"192.168.10.1"}}
	r := &Result{Started: at, adapters: []probe.Adapter{a}, ActiveHostLines: map[string]bool{host: true},
		Steps: []probe.Step{{Facts: map[string]string{
			"health.adapter": "cable", "health.link_mbps": link, "health.rss": "enabled", "health.autotuning": "normal", "health.proxy": "ok", "health.proxy_server": "private-user:pass@proxy", "health.hosts": "ok", "health.mtu": "1500",
		}}}}
	c := checker{adapters: r.adapters, active: pathInfo{adapter: &a}}
	r.current = c.captureReference(r, []string{"route1"})
	return r
}
func TestNetworkReferenceRoundTripAndStaleWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "network-baseline.dat")
	now := time.Now()
	base := refResult(now, "1.1.1.1", "1000", "0.0.0.0 private.site # block")
	base.CompareReference(path)
	if !base.CanSaveReference() || base.CanDeleteReference() || base.Comparison != nil {
		t.Fatal(base)
	}
	if err := base.ChangeReference(path, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "1.1.1.1") {
		t.Fatal(err, "plaintext")
	}
	base.CompareReference(path)
	if base.Comparison == nil || len(base.Comparison.Changes) != 0 {
		t.Fatal(base.Comparison)
	}
	after := refResult(now.Add(time.Hour), "9.9.9.9", "100", "0.0.0.0 NEW.site")
	after.CompareReference(path)
	d := after.Comparison
	if d == nil || len(d.Changes) != 3 || d.Changes[0].Key != "link_mbps" || d.Changes[1].NewLabel != "9.9.9.9" || d.Changes[2].Added != 1 || d.Changes[2].Removed != 1 {
		t.Fatal(d)
	}
	raw, _ := json.Marshal(d)
	for _, x := range []string{"private", "9.9.9.9", "1.1.1.1", "route1", "192.168"} {
		if strings.Contains(string(raw), x) {
			t.Fatal(string(raw))
		}
	}
	if err := after.ChangeReference(path, true); err != nil {
		t.Fatal(err)
	}
	if base.ChangeReference(path, true) == nil || base.ChangeReference(path, false) == nil {
		t.Fatal("overwrote a newer reference")
	}
	after.CompareReference(path)
	if err := after.ChangeReference(path, false); err != nil {
		t.Fatal(err)
	}
	after.CompareReference(path)
	if after.Comparison != nil || after.ReferenceError || after.CanDeleteReference() {
		t.Fatal(after)
	}
}
func TestNetworkReferencePartialOrCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "network-baseline.dat")
	if err := os.WriteFile(path, []byte("malformed file"), 0600); err != nil {
		t.Fatal(err)
	}
	a := refResult(time.Now(), "9.9.9.9", "1000", "0.0.0.0 a.example # comment")
	b := refResult(time.Now(), "9.9.9.9", "1000", "0.0.0.0  A.example")
	delete(b.current.Fields, "mtu")
	if d := difference(a.current, b.current); len(d.Changes) != 0 || len(d.Unavailable) == 0 {
		t.Fatal(d)
	}
	a.CompareReference(path)
	if !a.ReferenceError || a.CanSaveReference() || !a.CanDeleteReference() || a.ChangeReference(path, true) == nil {
		t.Fatal("invalid baseline overwritten")
	}
	if data, _ := os.ReadFile(path); string(data) != "malformed file" {
		t.Fatal("lost file")
	}
	if err := a.ChangeReference(path, false); err != nil {
		t.Fatal(err)
	}
}
