package inspect

import (
	"context"
	"testing"
	"time"
	"whynet/internal/live"
	"whynet/internal/probe"
)

func TestTimelineMatchesOnlyThisRecording(t *testing.T) {
	at := time.Now().Add(-time.Minute)
	l := newTimeline(t.Context(), at, at.Add(10*time.Second), func(ctx context.Context, s logSource, h int) logRead {
		if s.key == "wifi" {
			return logRead{[]JournalEntry{{At: at.Add(-time.Millisecond)}, {At: at.Add(8 * time.Second), Kind: "wifi_off"}, {At: at.Add(12 * time.Second)}}, "ok"}
		}
		return logRead{state: "ok"}
	})
	restore := 6
	m := &live.Monitoring{Started: at.Add(time.Second), Samples: 9, Signals: []probe.TimedEvent{{At: at.Add(time.Second), Source: "network", Kind: "signal", Value: 32}}, Incidents: []live.Incident{{Start: 3, Restored: &restore, Kind: "external"}}}
	addControls(l, m)
	l.Sort()
	if len(l.Events) != 4 || l.Events[0].Kind != "signal" || l.Events[2].Kind != "external_restored" || l.Events[3].Kind != "wifi_off" || l.Partial {
		t.Fatal(l)
	}
	if l.Events[1].At.Sub(at) != 4*time.Second {
		t.Fatal("relative clocks did not align")
	}
}

func TestLibraryTimelineReplacesOnlyTheSelectedGame(t *testing.T) {
	start := time.Now()
	source := &probe.Timeline{From: start, To: start.Add(time.Minute), Controls: 55}
	source.Add(probe.TimedEvent{At: start.Add(15 * time.Second), Source: "windows", Kind: "wifi_off"})
	one := LibraryTimeline(source, &probe.LibrarySummary{Events: []probe.SteamChange{{AtS: 10, Asset: "icon", Kind: "appeared"}, {AtS: 20, Asset: "hero", Kind: "changed"}}})
	two := LibraryTimeline(one, &probe.LibrarySummary{Events: []probe.SteamChange{{AtS: 17, Asset: "hero", Kind: "removed"}, {AtS: 100, Asset: "hero", Kind: "changed"}}})
	if len(source.Events) != 1 || len(one.Events) != 3 || one.Events[0].Detail != "icon.appeared" || len(two.Events) != 2 || two.Events[0].Kind != "wifi_off" || two.Events[1].Detail != "hero.removed" || two.Controls != 55 {
		t.Fatal(source, one, two)
	}
	if LibraryTimeline(nil, &probe.LibrarySummary{}) != nil {
		t.Fatal("timeline enabled without consent")
	}
}
