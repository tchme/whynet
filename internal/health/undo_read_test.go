package health

import (
	"bytes"
	"errors"
	"testing"
)

func TestInspectUndoReportsUnreadableSettingAndAllowsRetry(t *testing.T) {
	entry := testEntry(Action{ID: "dns_source", Adapter: "Wi-Fi", Index: 7, Value: "dhcp"}, "static")
	entry.Before.Values = []string{"192.0.2.53"}
	entry.Undo.Values = entry.Before.Values
	path := writeJournal(t, entry)
	saved := fileBytes(t, path)
	version := journalVersion([]undoEntry{entry})
	for _, reason := range []string{"access denied", "the DNS adapter is no longer available"} {
		t.Run(reason, func(t *testing.T) {
			actions, issues, available, got := inspectUndo(path, func(undoEntry) (string, error) {
				return "", errors.New(reason)
			})
			if available || len(issues) != 1 || !issues[0].Action.Equal(entry.Undo) || issues[0].Reason != reason {
				t.Errorf("issues %+v, available %t", issues, available)
			}
			if len(actions) != 1 || !actions[0].Equal(entry.Undo) || got != version || !bytes.Equal(fileBytes(t, path), saved) {
				t.Errorf("actions %+v, journal version %q, want unchanged %q", actions, got, version)
			}
		})
	}

	states := journalStates{fixKey(entry.Undo): entry.After}
	actions, issues, available, got := inspectUndo(path, states.eligible)
	if !available || len(issues) != 0 || len(actions) != 1 || !actions[0].Equal(entry.Undo) || got != version || !bytes.Equal(fileBytes(t, path), saved) {
		t.Errorf("retry: actions %+v, issues %+v, available %t, version %q", actions, issues, available, got)
	}
}

func TestInspectUndoReadErrorBlocksOnlyTheSameSetting(t *testing.T) {
	newer := testEntry(proxyFix, "1")
	older := testEntry(newer.Undo, "0")
	independent := testEntry(rssFix, "rss=disabled")
	path := writeJournal(t, newer, older, independent)
	states := journalStates{fixKey(rssFix): independent.After}
	actions, issues, available, _ := inspectUndo(path, func(e undoEntry) (string, error) {
		if e.Undo.Equal(older.Undo) {
			t.Fatal("checked an older change behind an unreadable setting")
		}
		if e.Undo.Equal(newer.Undo) {
			return "", errors.New("access denied")
		}
		return states.eligible(e)
	})
	if len(actions) != 3 || !available || len(issues) != 1 || !issues[0].Action.Equal(newer.Undo) {
		t.Errorf("actions %+v, issues %+v, available %t", actions, issues, available)
	}
}
