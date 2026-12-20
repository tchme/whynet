package probe

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTimelineChangeDetection(t *testing.T) {
	dir := t.TempDir()
	id, hash := "20585699", strings.Repeat("a", 40)
	meta := steamMeta{id: id, icon: hash, hero: hash + "/library_hero.jpg"}
	r := openSteam(dir)
	if r == nil {
		t.Fatal("no local reader")
	}
	defer r.root.Close()
	var trace SteamTimeline
	var f fileWatch
	sample := func(ms int) {
		icon, _ := r.selectedFiles(meta)
		f.sample(&trace, "icon", icon, time.Duration(ms)*time.Millisecond)
	}
	sample(0)
	path := steamFixture(t, dir, filepath.Join("appcache", "librarycache", id, hash+".jpg"), "one")
	sample(250)
	if err := os.WriteFile(path, []byte("more"), 0600); err != nil {
		t.Fatal(err)
	}
	sample(500)
	sample(750)
	sample(1000)
	sample(1250)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	sample(1500)
	want := []string{"missing", "appeared", "changed", "settled", "removed"}
	if trace.Partial || len(trace.Events) != len(want) {
		t.Fatal(trace)
	}
	for i, k := range want {
		if trace.Events[i].Kind != k || trace.Events[i].Asset != "icon" {
			t.Fatalf("transition %d: %+v", i, trace.Events)
		}
	}
	if trace.Events[3].AtS != 1 {
		t.Fatal("stable before half a second")
	}
	raw, _ := json.Marshal(trace)
	for _, x := range []string{id, hash, "appcache", "one", "more"} {
		if strings.Contains(string(raw), x) {
			t.Fatal("private metadata", string(raw))
		}
	}
	f.sample(&trace, "icon", steamFile{state: "ambiguous"}, 2*time.Second)
	if !trace.Partial || trace.Events[len(trace.Events)-1].Kind != "unknown" {
		t.Fatal("ambiguous state treated as missing")
	}
	for i := range 500 {
		f.sample(&trace, "icon", steamFile{state: "present", size: int64(i)}, time.Duration(i)*time.Second)
	}
	if len(trace.Events) != maxAppEvents {
		t.Fatal("trace unbounded")
	}
}

func TestTimelineMissingCacheAndTCPBaseline(t *testing.T) {
	start := time.Now()
	var selection *SteamSelection
	if tr := selection.trace(t.Context(), start)(time.Now()); !tr.Partial || tr.Polls != 0 {
		t.Fatal("missing Steam path")
	}
	r := newRecorder()
	r.trace = true
	pids := map[uint32]bool{9: true}
	rows := []tcpRow{{PID: 9, Local: netip.MustParseAddrPort("192.168.1.1:1024"), Remote: netip.MustParseAddrPort("1.1.1.1:443"), State: tcpEstab}}
	r.add(start, rows, pids)
	if len(r.tcpAt) != 0 {
		t.Fatal("counted an established connection from before capture")
	}
	rows = append(rows, tcpRow{PID: 9, Local: netip.MustParseAddrPort("192.168.1.1:1025"), Remote: rows[0].Remote, State: tcpSynSent})
	r.add(start.Add(time.Second), rows, pids)
	rows[1].State = tcpEstab
	r.add(start.Add(2*time.Second), rows, pids)
	if len(r.tcpAt) != 1 || r.tcpAt[0] != 1 {
		t.Fatal("wrong connection times", r.tcpAt)
	}
}

func TestTimelineEvidence(t *testing.T) {
	good := SteamImage{Before: "present", State: "ok"}
	a := &AppActivity{Profile: "steam", Timeline: &SteamTimeline{Polls: 29, Events: []SteamChange{{0, "icon", "present"}, {0, "hero", "present"}}}, Artwork: &SteamArtwork{Icon: good, Hero: good}, Marks: []AppMark{{AtS: 1}, {AtS: 6}}}
	facts := func() map[string]string {
		s := Step{Facts: map[string]string{}}
		activityFacts(&s, a, nil, UDPRecording{})
		return s.Facts
	}
	if f := facts(); f["app.timeline_cached"] != "true" || f["app.timeline_pairs"] != "1" {
		t.Fatal(f)
	}
	a.Artwork.Icon.Changed = true
	if facts()["app.timeline_cached"] != "" {
		t.Fatal("cache update ignored")
	}
	a.Artwork.Icon.Changed = false
	a.Timeline.Partial = true
	if facts()["app.timeline_cached"] != "" {
		t.Fatal("incomplete sampling treated as identical files")
	}
	a.Timeline.Partial = false
	a.Marks = a.Marks[:1]
	if f := facts(); f["app.timeline_cached"] != "" || f["app.timeline_pairs"] != "0" {
		t.Fatal(f)
	}
}
