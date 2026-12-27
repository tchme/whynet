package report

import (
	"testing"
	"time"

	"whynet/internal/live"
	"whynet/locales"
	"whynet/rules"
)

func TestGameArchiveTargetWithPort(t *testing.T) {
	const bare, game = "play.example.org", "play.example.org:27015"
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			read := func(raw string) *Archive {
				t.Helper()
				res := &live.Result{
					Input: raw, Started: time.Unix(1700000000, 0).UTC(), Seconds: 15,
					Links: []live.LinkStats{{Link: live.Link{ID: "server"}, Sent: 15}},
				}
				md := LiveMarkdown(res, rules.Verdict{ID: "live_stable"}, tx, false, nil)
				a, err := ParseArchive([]byte(md))
				if err != nil {
					t.Fatalf("read %q: %v", raw, err)
				}
				return a
			}
			for _, tc := range []struct {
				left, right, repeat string
				compare             bool
			}{
				{bare, bare, bare, true},
				{game, game, game, true},
				{bare, game, game, true},
				{game, bare, bare, true},
				{game, "PLAY.example.org.:1", "play.example.org:1", true},
				{game, "https://play.example.org:65535/path?hidden#private", "play.example.org:65535", true},
				{game, "other.example.org:27015", "other.example.org:27015", false},
				{"1.1.1.1", "1.1.1.1:27015", "1.1.1.1:27015", true},
				{"", "", "", true},
				{"", game, game, false},
			} {
				v := ArchiveTable([2]*Archive{read(tc.left), read(tc.right)}, tx)
				r := v.Cards[1].Repeat
				if r == nil || r.Kind != "live" || r.Target != tc.repeat {
					t.Errorf("%q repeat = %+v, want live %q", tc.right, r, tc.repeat)
				}
				if (v.Table != nil) != tc.compare || (v.Note == tx.Tools["archive_different"]) == tc.compare {
					t.Errorf("%q vs %q comparable = %v, want %v", tc.left, tc.right, v.Table != nil, tc.compare)
				}
			}
			for _, raw := range []string{
				"localhost", "localhost:27015", "example.lan:27015", "127.0.0.1", "10.0.0.1:27015",
				"192.0.2.1:27015", "[::1]", "[2001:4860:4860::8888]:27015", "[play.example.org]:27015",
				"[computer-name]:27015", "203.0.x.x:27015", "https://user:pass@play.example.org:27015/",
				"ftp://play.example.org:27015", bare + ":", bare + ":bad", bare + ":0", bare + ":65536",
			} {
				v := ArchiveTable([2]*Archive{read(raw), read(raw)}, tx)
				if v.Cards[0].Repeat != nil || v.Table != nil {
					t.Errorf("%q: unsafe repeat or comparison", raw)
				}
			}
		})
	}
}
