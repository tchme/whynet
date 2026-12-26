package report

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"whynet/internal/probe"
	"whynet/locales"
	"whynet/rules"
)

func TestMaskedLocalExportTarget(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		tx, err := locales.Load(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			host  string
			local bool
		}{
			{"LAB-PC", true}, {"lab-pc", true}, {"Lab-Pc.LoCaL", true}, {"203.0.113.15", true},
			{"LAB-PC.example.org", false}, {"cdn.LAB-PC.example.org", false},
			{"other-LAB-PC.local", false}, {"LAB-PC2.local", false},
			{"203.0.113.155", false}, {"public.example.org", false},
		} {
			t.Run(lang+"/"+tc.host, func(t *testing.T) {
				raw := "https://" + tc.host + "/page?secret=PRIVATE"
				res := &probe.Result{
					Input: raw, Host: tc.host, Started: time.Unix(1700000000, 0).UTC(),
					Mask: map[string]string{"LAB-PC": "[computer-name]", "203.0.113.15": "203.0.x.x"},
					Steps: []probe.Step{{ID: "local", Status: "ok", Evidence: map[string]any{
						"errors": map[string]string{tc.host: raw},
					}}},
				}
				v := rules.Verdict{ID: "all_ok"}
				for _, hide := range []bool{true, false} {
					md := Markdown(res, v, tx, hide)
					name := FileName(res, hide)
					text, block, _ := strings.Cut(md, "````json\n")
					for part, value := range map[string]string{"text": text, "json": block, "filename": name} {
						if hide && tc.local {
							if strings.Contains(strings.ToLower(value), "lab-pc") || strings.Contains(value, "203.0.113.15") {
								t.Errorf("%s exposes local target", part)
							}
						} else if !strings.Contains(value, tc.host) {
							t.Errorf("%s lost %q (hide=%v)", part, tc.host, hide)
						}
					}
					a, err := ParseArchive([]byte(md))
					if err != nil {
						t.Fatal(err)
					}
					check := a.saved.Check
					u, err := url.Parse(check.Input)
					if err != nil || u.Scheme != "https" || u.Hostname() != check.Host || u.Path != "/page" || hide && u.RawQuery != "" {
						t.Errorf("inconsistent exported URL %q for %q (hide=%v)", check.Input, check.Host, hide)
					}
					if !hide && (check.Input != raw || check.Host != tc.host || !strings.Contains(block, `"`+tc.host+`": "`+raw+`"`)) {
						t.Error("raw export lost the original target or evidence")
					}
				}
			})
		}
	}
}

func TestMaskedUnicodeLocalTarget(t *testing.T) {
	const input = "https://дом-ПК.local/page"
	host, _, err := probe.Target(input)
	if err != nil || !strings.HasPrefix(host, "xn--") {
		t.Fatal("expected a normalized site address", host, err)
	}
	public := strings.TrimSuffix(host, ".local") + ".example.org"
	for _, kind := range []string{"[computer-name]", "[user-name]"} {
		mask := map[string]string{"ДОМ-ПК": kind}
		res := &probe.Result{Host: host, Input: input, Mask: mask}
		replace := replacePrivate(mask, host)
		for _, s := range []string{FileName(res, true), replace(input + " " + host)} {
			if strings.Contains(s, host) || strings.Contains(strings.ToLower(s), "дом-пк") {
				t.Errorf("%s: local address survived normalization: %q", kind, s)
			}
		}
		other := &probe.Result{Host: public, Mask: mask}
		if replace(public) != public || FileName(other, true) != FileName(other, false) {
			t.Errorf("%s: masked unrelated public name %q", kind, public)
		}
		if len(mask) != 1 || mask["ДОМ-ПК"] != kind || !strings.Contains(FileName(res, false), host) {
			t.Error("export changed the source mask or raw filename")
		}
	}
}
