package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestHARPrivacy(t *testing.T) {
	// The page and the failed resource have distinct query and fragment markers.
	// Keep the similarly named public path as a positive control.
	const har = `{"log":{
		"pages":[{"title":"https://example.com/check?key=PAGE_PRIVATE#PAGE_FRAGMENT","pageTimings":{"onContentLoad":1250}}],
		"entries":[
			{"request":{"method":"GET","url":"https://example.com/check"},"response":{"status":200}},
			{"request":{"method":"GET","url":"https://example.com/app.js"},"response":{"status":200}},
			{"request":{"method":"GET","url":"https://example.com/icon.png"},"response":{"status":200}},
			{"request":{"method":"GET","url":"https://example.com/font.woff"},"response":{"status":200}},
			{"time":861,"request":{
				"method":"GET","url":"https://example.com/QUERY_PUBLIC.css?key=QUERY_PRIVATE#FILE_FRAGMENT",
				"headers":[{"name":"Authorization","value":"HEADER_PRIVATE"}],
				"cookies":[{"name":"session","value":"COOKIE_PRIVATE"}]
			},"response":{"status":404,"content":{"mimeType":"text/css","text":"BODY_PRIVATE"}}}
		]}}`
	private := []string{"PAGE_PRIVATE", "PAGE_FRAGMENT", "QUERY_PRIVATE", "FILE_FRAGMENT", "HEADER_PRIVATE", "COOKIE_PRIVATE", "BODY_PRIVATE"}
	for _, marker := range private {
		if !strings.Contains(har, marker) {
			t.Fatalf("HAR fixture lacks %q", marker)
		}
	}
	checkPrivate := func(t *testing.T, part, text string) {
		t.Helper()
		for _, marker := range private {
			if strings.Contains(text, marker) {
				t.Errorf("%s leaked %q", part, marker)
			}
		}
	}

	rs, markers, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	rec, err := probe.ParseHAR([]byte(har), markers)
	if err != nil {
		t.Fatal(err)
	}
	const page = "https://example.com/check"
	const file = "https://example.com/QUERY_PUBLIC.css"
	checkRecord := func(t *testing.T, r *probe.OwnRecord) {
		t.Helper()
		if r.Site != "example.com" || r.PageURL != page || r.Requests != 5 || r.ShownMs != 1250 ||
			len(r.Files) != 1 || r.Files[0] == nil ||
			r.Files[0].URL != file || r.Files[0].Error != "HTTP 404" || r.Files[0].Ms != 861 {
			t.Fatalf("lost or altered HAR evidence: %+v", r)
		}
	}
	checkRecord(t, rec)
	// A site query entered separately survives in the raw result (CLI -json).
	// Unlike HAR secrets discarded on import, it must be masked at export.
	const siteQuery = "INPUT_PRIVATE"
	res := &probe.Result{Input: rec.PageURL + "?tab=" + siteQuery, Host: rec.Site, Started: time.Unix(1700000000, 0).UTC()}
	res.Steps = []probe.Step{probe.OwnStep(rec, res)}
	before, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	checkPrivate(t, "parsed evidence", string(before))
	if !bytes.Contains(before, []byte(siteQuery)) {
		t.Fatal("site query missing from raw input")
	}
	private = append(private, siteQuery)

	v := rules.Match(rs, res.Facts())
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) {
			tx, err := locales.Load(lang)
			if err != nil {
				t.Fatal(err)
			}
			md := Markdown(res, v, tx, true)
			text, block, _ := strings.Cut(md, "````json\n")
			raw, _, _ := strings.Cut(block, "````\n")
			checkPrivate(t, "Markdown", text)
			checkPrivate(t, "embedded JSON", raw)
			line := locales.Fill(tx.Report["own_line"], map[string]string{"site": "example.com", "requests": "5", "shown": "1250"})
			for _, want := range []string{line, file, "HTTP 404", "| 861 |", "`own.requests`: 5"} {
				if !strings.Contains(text, want) {
					t.Errorf("Markdown lost %q", want)
				}
			}
			var data struct {
				Check struct {
					Steps []struct {
						Evidence struct{ Record probe.OwnRecord }
					}
				}
			}
			if err := json.Unmarshal([]byte(raw), &data); err != nil || len(data.Check.Steps) != 1 {
				t.Fatalf("missing own step or invalid report data: %v", err)
			}
			checkRecord(t, &data.Check.Steps[0].Evidence.Record)
			a, err := ParseArchive([]byte(md))
			if err != nil || a.repeat == nil || a.repeat.Target != page || len(a.saved.Check.Steps) != 1 ||
				a.saved.Check.Steps[0].Facts["own.requests"] != "5" {
				t.Errorf("archive lost page or request count: %v", err)
			}
			if after, err := json.Marshal(res); err != nil || !bytes.Equal(before, after) {
				t.Error("rendering changed the source evidence")
			}
		})
	}
}
