// Package report builds the AI report: one Markdown file with everything a
// check learned, readable by a person and ready to drop into a chat with an AI.
package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"

	"whynet/internal/probe"
	"whynet/internal/second"
	"whynet/locales"
	"whynet/rules"
)

// Version is a variable so a test build can claim to be older and a CI build can carry its commit
// (1.2.0-4ace281): -ldflags "-X whynet/internal/report.Version=0.1.0".
var Version = "2.8.2"

func ruleLabel(t *locales.Texts, revision uint32) string {
	if revision == 0 {
		return t.UI["rules_builtin"]
	}
	return locales.Fill(t.UI["rules_revision"], map[string]string{"n": strconv.FormatUint(uint64(revision), 10)})
}

// cell makes text safe inside a Markdown table cell.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ", "\r", "").Replace(s)
}

// FileName is a file name for the report on res, safe on Windows.
func FileName(res *probe.Result, hide bool) string {
	host := fileTarget(res.Host, res.Mask, hide)
	return fmt.Sprintf("whynet-%s-%s.md", host, res.Started.Format("2006-01-02-150405"))
}

func fileTarget(target string, mask map[string]string, hide bool) string {
	if hide {
		target = replacePrivate(mask, target)(target)
	}
	return strings.NewReplacer(":", "_", "/", "_", `\`, "_").Replace(target)
}

// Markdown renders a site report. URL fields and URL details in diagnostics are
// masked on export only. The original result can still be used for a raw export.
func Markdown(res *probe.Result, v rules.Verdict, t *locales.Texts, hide bool) string {
	return SiteMarkdown(res, v, t, hide, nil, nil)
}

// SiteMarkdown includes previous measurements only for a deliberate comparison.
func SiteMarkdown(res *probe.Result, v rules.Verdict, t *locales.Texts, hide bool, previous *SiteSummary, remote *second.Observation) string {
	facts := res.Facts()
	d := t.SiteDiagnosis(v.ID, facts)
	r := t.Report
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	input := strings.TrimSpace(res.Input)
	if hide {
		input = maskSiteURL(input, true)
	}

	w("# %s\n\n", r["title"])
	w("> **%s** %s\n\n", r["ai_label"], r["ai_prompt"])

	w("## %s\n\n", r["summary"])
	w("- %s: %s (`%s`)\n", r["site"], input, res.Host)
	w("- %s: %s\n", r["time"], res.Started.Format("2006-01-02 15:04:05 -07:00"))
	w("- %s: **%s** (%s). %s\n", r["verdict"], d.Title, t.Confidence[v.Confidence], locales.Fill(d.Explain, facts))
	w("- %s: %s\n", t.UI["rules_name"], ruleLabel(t, v.Revision))
	w("- %s: %s\n", r["advice"], locales.Fill(d.Advice, facts))
	writeEnv(w, t, res.Steps, facts, hide)
	if hide {
		w("- %s\n", r["privacy_site_urls"])
	}
	data := map[string]any{"verdict": v, "check": res}
	if remote != nil && remote.Host == res.Host {
		w("\n## %s\n\n%s\n", t.UI["second_title"], SecondText(*remote, t))
		data["second_network"] = remote
	}
	if previous != nil {
		c := CompareSite(*previous, SummarizeSite(res, v), t)
		w("\n## %s\n\n", t.Live["compare_title"])
		w("| %s | %s | %s |\n|---|---|---|\n", t.UI["compare_metric"], t.Live["compare_before"], t.Live["compare_after"])
		for _, row := range c.Rows {
			w("| %s | %s | %s |\n", cell(row.Label), cell(row.Before), cell(row.After))
		}
		w("\n%s\n", c.Note)
		data["previous"] = previous
	}
	writeSteps(w, t, res.Steps)

	for _, s := range res.Steps {
		if br, ok := s.Evidence["browser"].(probe.BrowserResult); ok {
			w("\n## %s\n\n", r["browser"])
			if len(br.Hosts) == 0 {
				w("%s\n", locales.Fill(r["browser_none"], map[string]string{"status": br.Status + " " + br.Error}))
				continue
			}
			w("%s\n|---|---|---|---|\n", r["browser_cols"])
			for _, h := range br.Hosts[:min(25, len(br.Hosts))] {
				var errs []string
				for _, e := range slices.Sorted(maps.Keys(h.Errors)) {
					errs = append(errs, fmt.Sprintf("%s ×%d", e, h.Errors[e]))
				}
				w("| %s | %d | %d | %s |\n", cell(h.Host), h.Requests, h.Failed, cell(strings.Join(errs, ", ")))
			}
			if len(br.Slow) > 0 {
				w("\n## %s\n\n%s\n|---|---|---|---|---|---|---|\n", r["slow"], r["slow_cols"])
				for _, f := range br.Slow {
					var phases []string
					for _, k := range probe.PhaseOrder {
						if ms, ok := f.Phases[k]; ok {
							phases = append(phases, fmt.Sprintf("%s %d", k, ms))
						}
					}
					more := ""
					if f.Unfinished {
						more = "+"
					}
					w("| %s | %s | %d | %d%s | %s | %s | %s |\n", cell(f.URL), t.Kinds[f.Kind], f.StartMs, f.Ms, more, t.Phases[f.Phase], strings.Join(phases, " · "), cell(f.Error))
				}
			}
		}
		if d := ImageDNS(t, s); d != nil {
			w("\n## %s\n\n%s\n\n", d.Title, d.Hint)
			w("| %s | %s | %s |\n|---|---:|---:|\n", d.Headers[0], d.Headers[1], d.Headers[2])
			for _, row := range d.Rows {
				w("| %s | %s | %s |\n", cell(row[0]), cell(row[1]), cell(row[2]))
			}
			if d.Note != "" {
				w("\n%s\n", d.Note)
			}
		}
		if hosts, ok := s.Evidence["hosts"].([]*probe.HostCheck); ok {
			w("\n## %s\n\n%s\n|---|---|---|---|---|\n", r["content"], r["content_cols"])
			for _, h := range hosts {
				kinds := make([]string, len(h.Kinds))
				for i, k := range h.Kinds {
					kinds[i] = t.Kinds[k]
				}
				detail := h.Detail
				if h.BrowserOK {
					detail += " (the browser loaded from it fine: not counted)"
				}
				if h.KBps > 0 {
					detail += fmt.Sprintf(", %d KB/s", h.KBps)
				}
				if h.PingTLS {
					detail += "; " + r["ping_tls"]
				}
				ping := "—"
				if h.PingMs > 0 {
					ping = fmt.Sprint(h.PingMs)
				}
				if h.Lost > 0 {
					ping += " (" + locales.Fill(r["lost"], map[string]string{"lost": fmt.Sprint(h.Lost), "tries": fmt.Sprint(h.Tries)}) + ")"
				}
				w("| %s | %s | %s | %s | %s |\n", cell(h.Host), cell(strings.Join(kinds, ", ")), ping, cell(t.Results[h.Result]), cell(detail))
			}
		}
		if rec, ok := s.Evidence["record"].(*probe.OwnRecord); ok {
			line := r["own_line"]
			if rec.ShownMs <= 0 {
				line = r["own_line_unknown"]
			}
			w("\n## %s\n\n%s %s\n", r["own"], locales.Fill(line, map[string]string{
				"site": rec.Site, "requests": fmt.Sprint(rec.Requests), "shown": fmt.Sprint(rec.ShownMs)}), r["own_details"])
			if len(rec.Files) > 0 {
				w("\n%s\n|---|---|---|---|---|---|---|---|\n", r["own_cols"])
			}
			for _, f := range rec.Files[:min(40, len(rec.Files))] {
				var phases []string
				for _, k := range probe.PhaseOrder {
					if ms, ok := f.Phases[k]; ok {
						phases = append(phases, fmt.Sprintf("%s %d", k, ms))
					}
				}
				ad, whynet := "", "—"
				if f.Ad {
					ad = t.Values["true"]
				}
				switch wn := f.Whynet; {
				case wn != nil && wn.File:
					whynet = fmt.Sprintf("file: ok=%v, %d ms", wn.OK, wn.Ms)
				case wn != nil:
					whynet = fmt.Sprintf("server: %d of %d came", wn.Loaded, wn.Requests)
				}
				w("| %s | %s | %s | %d | %s | %s | %s | %s |\n", cell(f.URL), t.Kinds[f.Kind], f.What, f.Ms,
					strings.Join(phases, " · "), cell(f.Error), ad, whynet)
			}
		}
	}

	return finishReport(b.String(), r, data, hide, res.Mask)
}

var (
	// Profile folders can differ from the login in case, length or spelling.
	profilePath  = regexp.MustCompile(`(?i)([a-z]:[\\/]users[\\/])[^\\/\r\n:*?"<>|]+([\\/:"\r\n]|$)`)
	urlAuthority = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?//`)
	embeddedURL  = regexp.MustCompile(`(?i)(?:(?:https?|wss?):)?//[^\s"<>\x60]+`)
	quotedURL    = regexp.MustCompile(`(?:(?:Location header|parse) )?"(?:[^"\\]|\\.)*"`)
	// Strip credentials from each Windows proxy entry before treating an
	// embedded URL as a whole. Lists may mix bare and scheme-prefixed logins.
	proxyLogin = regexp.MustCompile(`(//)[^/;\s?#"<>\x60]+@|(^|[\s;=("'|<>«\x60])[^:/;=\s]+:(?:/?[^/;\s][^;\s]*|/?)@`)
)

// Split the delimiters directly so a malformed URL in an error can still be masked.
func maskSiteURL(raw string, input bool) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	prefix := urlAuthority.FindString(raw)
	if prefix == "" && !input {
		return raw
	}
	authority, tail, hasPath := strings.Cut(raw[len(prefix):], "/")
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = authority[i+1:]
	}
	if hasPath {
		return prefix + authority + "/" + tail
	}
	return prefix + authority
}

func maskSiteText(text string) string {
	if strings.Contains(text, ":") {
		text = profilePath.ReplaceAllString(text, "$1[user-name]$2")
	}
	if strings.Contains(text, "@") {
		text = proxyLogin.ReplaceAllString(text, "$1$2")
	}
	// net/http quotes URLs, including a malformed relative Location, in its errors.
	text = quotedURL.ReplaceAllStringFunc(text, func(quoted string) string {
		i := strings.IndexByte(quoted, '"')
		raw, err := strconv.Unquote(quoted[i:])
		if err != nil || i == 0 && !urlAuthority.MatchString(raw) {
			return quoted
		}
		return quoted[:i] + strconv.Quote(maskSiteURL(raw, false))
	})
	return embeddedURL.ReplaceAllStringFunc(text, func(raw string) string { return maskSiteURL(raw, false) })
}

// Mask detached string values before JSON escaping, preserving numbers and booleans.
func finishReport(text string, r map[string]string, data map[string]any, hide bool, masks ...map[string]string) string {
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if hide {
		// A login such as "user" must not rewrite a masked profile path a second time.
		private := map[string]string{"[user-name]": "[user-name]"}
		for _, mask := range masks {
			maps.Copy(private, mask)
		}
		site, isSite := data["check"].(*probe.Result)
		host := ""
		if isSite {
			host = site.Host
		}
		replace := replacePrivate(private, host)
		text = maskSiteText(text)
		text = replace(text)
		buf, err := json.Marshal(data)
		if err != nil {
			return text + "\n\n" + replace(err.Error())
		}
		dec := json.NewDecoder(bytes.NewReader(buf))
		dec.UseNumber()
		var detached map[string]any
		if err := dec.Decode(&detached); err != nil {
			return text + "\n\n" + replace(err.Error())
		}
		if isSite {
			detached["check"].(map[string]any)["input"] = maskSiteURL(strings.TrimSpace(site.Input), true)
		}
		data = maskValue(detached, replace, "").(map[string]any)
	}
	if err := enc.Encode(data); err != nil {
		raw.WriteString(err.Error())
	}
	return text + fmt.Sprintf("\n## %s\n\n````json\n%s````\n\n%s %s\n", r["raw"], raw.String(), r["footer"], Version)
}

// replacePrivate replaces the private values standing as whole words: a user called "art" must not
// break "start". The checked site's own address stays readable when only the user name is part of it.
func replacePrivate(private map[string]string, host string) func(string) string {
	type value struct{ key, mask string }
	values := make([]value, 0, len(private))
	for key, mask := range private {
		if key == "" {
			continue
		}
		values = append(values, value{key, mask})
		if mask == "[computer-name]" || mask == "[user-name]" && key != mask {
			// A shared PC/login name has only the login mask. Its IDNA form is a host label.
			ascii, err := idna.Lookup.ToASCII(strings.ToLower(key))
			if err == nil && ascii != "" && !strings.EqualFold(ascii, key) {
				values = append(values, value{ascii, "[computer-name]"})
			}
		}
	}
	slices.SortFunc(values, func(a, b value) int {
		if len(a.key) != len(b.key) {
			return len(b.key) - len(a.key) // the longest first
		}
		return strings.Compare(a.key, b.key)
	})
	protectHost := host != ""
	for _, v := range values {
		if end, mask := privateMatch(host, 0, v.key, v.mask); end > 0 && (end == len(host) || mask != "[user-name]") {
			protectHost = false // the address itself is private
			break
		}
	}
	return func(s string) string {
		var b strings.Builder
	next:
		for i := 0; i < len(s); {
			if protectHost && len(s)-i >= len(host) && strings.EqualFold(s[i:i+len(host)], host) && wholeWord(s, i, i+len(host)) {
				b.WriteString(s[i : i+len(host)])
				i += len(host)
				continue
			}
			for _, v := range values {
				if end, mask := privateMatch(s, i, v.key, v.mask); end > 0 {
					// Brackets denote an IP literal in a URL, not a DNS label.
					if mask == "[computer-name]" && (strings.EqualFold(host, v.key) || strings.HasSuffix(s[:i], "//") || localSuffix.MatchString(s[end:])) {
						mask = "computer-name"
					}
					b.WriteString(mask)
					i = end
					continue next
				}
			}
			b.WriteByte(s[i])
			i++
		}
		return b.String()
	}
}

// A PC name can also appear in a local address or an executable basename.
// Do not match a label inside an unrelated domain or a longer machine name.
var (
	localSuffix = regexp.MustCompile(`(?i)^\.(?:local|lan)\.?(?:$|[^\pL\pN._-])`)
	targetEnd   = regexp.MustCompile(`(?i)^(?:\.(?:local|lan))?(?:\.exe)?\.?(?:$|[^\pL\pN._-])`)
)

func privateMatch(s string, i int, key, mask string) (int, string) {
	end := i + len(key)
	exact := strings.HasPrefix(s[i:], key)
	if !exact {
		if mask != "[computer-name]" && mask != "[user-name]" {
			return 0, ""
		}
		// Case-equivalent letters can have different UTF-8 lengths (K and K).
		end = i
		for len(key) > 0 {
			_, n := utf8.DecodeRuneInString(key)
			_, m := utf8.DecodeRuneInString(s[end:])
			if !strings.EqualFold(key[:n], s[end:end+m]) {
				return 0, ""
			}
			key = key[n:]
			end += m
		}
	}
	if !wholeWord(s, i, end) || strings.HasPrefix(s[end:], "://") {
		return 0, ""
	}
	// Windows records only the login mask when the PC and the user share a name.
	if mask == "[user-name]" {
		if localSuffix.MatchString(s[end:]) {
			mask = "[computer-name]"
		} else if !exact {
			return 0, ""
		}
	}
	if mask == "[computer-name]" && (i > 0 && strings.ContainsAny(s[i-1:i], ".-_") || !targetEnd.MatchString(s[end:])) {
		return 0, ""
	}
	return end, mask
}

// An escape before a value ends in a letter or a digit without being a part of the word: \nivan, %5Civan.
var escapeBefore = regexp.MustCompile(`(?:\\[a-z]|%[0-9A-Fa-f]{2}|\\u[0-9A-Fa-f]{4})$`)

func wholeWord(s string, from, to int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before, _ := utf8.DecodeLastRuneInString(s[:from])
	first, _ := utf8.DecodeRuneInString(s[from:])
	last, _ := utf8.DecodeLastRuneInString(s[:to])
	after, _ := utf8.DecodeRuneInString(s[to:])
	return !(word(last) && word(after)) && (!(word(before) && word(first)) || escapeBefore.MatchString(s[max(0, from-6):from]))
}

func reportIdentifier(parent, key string) bool {
	switch parent {
	case "findings":
		return key == "ID" || key == "Kind" || key == "Area" || key == "Fix" || key == "Confidence"
	case "facts", "headers", "error", "errors", "evidence", "computer":
		return false
	}
	switch key {
	case "id", "started", "status", "kind", "confidence", "state":
		return true
	case "name":
		return parent == "phases"
	}
	return false
}

// The tree is detached from the live check. Preserve schema names and
// identifiers, but scrub even the keys in maps containing external data.
func maskValue(value any, replace func(string) string, parent string) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		// Only external dictionaries (for example browser error messages and
		// site hosts) have private keys. Step evidence also contains ordinary
		// typed structures, whose field names must survive a round trip.
		external := parent == "errors" || parent == "error"
		for key, field := range value {
			outKey, next := key, key
			if external {
				next = "errors"
			}
			if external || parent == "sites" || (parent != "facts" && parent != "When" && strings.ContainsAny(key, "./\\:@ ?#")) {
				outKey = replace(maskSiteText(key))
			}
			if s, ok := field.(string); ok {
				switch {
				case key == "to" || key == "final_url" || strings.EqualFold(key, "Location"):
					field = maskSiteURL(s, false)
				case reportIdentifier(parent, key):
					out[outKey] = s
					continue
				}
			}
			out[outKey] = maskValue(field, replace, next)
		}
		return out
	case []any:
		// The check's sites array contains typed rows. Only the verdict map
		// uses host names for its keys.
		if parent == "sites" {
			parent = "site"
		}
		for i, field := range value {
			value[i] = maskValue(field, replace, parent)
		}
	case string:
		return replace(maskSiteText(value))
	}
	return value
}

// writeEnv writes the summary lines about this computer and its network: OS, ISP, the path to
// the site, a DPI-bypass tool, what the report hides.
func writeEnv(w func(string, ...any), t *locales.Texts, steps []probe.Step, facts map[string]string, hide bool) {
	r := t.Report
	if len(steps) > 0 && steps[0].ID == "local" {
		ev := steps[0].Evidence
		if osv, _ := ev["os"].(string); osv != "" {
			w("- %s: %s\n", r["computer"], osv)
		}
		if pub, _ := ev["public"].(map[string]string); pub["isp"] != "" {
			w("- %s: %s (%s, %s)\n", r["isp"], pub["isp"], pub["asn"], pub["country"])
		}
	}
	if facts["http.via_vpn"] != "" {
		w("- %s: %s\n", r["path"], t.Note(facts, false))
	}
	if facts["local.dpi_tool"] != "" && (facts["local.dpi_tool"] != "none" || facts["local.dpi_installed"] == "true") {
		plain := t.Plain(facts)
		if plain["tcp.dpi_ipset"] == "" {
			plain["tcp.dpi_ipset"] = t.Values["unknown"]
		}
		w("- %s: %s\n", r["dpi"], locales.Fill(r["dpi_line"], plain))
		// Raw values: the words Flowseal's own service.bat menu shows, so the person can match them.
		if facts["local.dpi_game_filter"] != "" && facts["local.dpi_ipset_filter"] != "" {
			w("- %s: %s\n", r["flowseal"], locales.Fill(r["flowseal_line"], facts))
		}
	}
	privacy := r["privacy_shown"]
	if hide {
		privacy = r["privacy_hidden"]
	}
	w("- %s: %s\n", r["privacy"], privacy)
}

// ImageDNSTable is shared by the window, console and Markdown report. Only
// the raw evidence contains the individual addresses and response codes.
type ImageDNSTable struct {
	Title   string
	Headers [3]string
	Rows    [][3]string
	Hint    string
	Note    string
}

func ImageDNS(t *locales.Texts, s probe.Step) *ImageDNSTable {
	rows, _ := s.Evidence["image_dns"].([]probe.ImageDNSRow)
	if len(rows) == 0 {
		return nil
	}
	r := t.UI
	table := &ImageDNSTable{
		Title:   locales.Fill(r["image_dns"], map[string]string{"host": s.Facts["res.image_host"]}),
		Headers: [3]string{r["image_dns_server"], r["image_dns_success"], r["image_dns_time"]},
		Hint:    r["image_dns_method"],
	}
	if s.Facts["res.image_fail_both"] != "true" || s.Facts["res.image_alt_clean"] != "true" {
		table.Note = r["image_dns_neutral"]
	}
	if s.Facts["res.image_ok_ip"] != "" && s.Facts["res.image_failed_ip"] != "" {
		table.Note = strings.TrimSpace(locales.Fill(r["image_dns_pair"], s.Facts) + " " + table.Note)
	}
	for _, row := range rows {
		name, score, duration := row.Label(), row.Score(), "—"
		if row.Server == "" {
			name = r["image_dns_system"]
		}
		if row.Success > 0 {
			duration = fmt.Sprintf("%d %s", row.MedianMs, t.Report["ms"])
			if row.MedianMs == 0 {
				duration = "<1 " + t.Report["ms"]
			}
		} else if !slices.ContainsFunc(row.Rounds, func(rd probe.ImageDNSRound) bool { return len(rd.Tries) > 0 }) {
			// A DNS timeout says nothing about whether the image exists.
			// Once any download ran, retain the actual score instead.
			var timeouts, failures, skipped int
			for _, rd := range row.Rounds {
				switch rd.DNS {
				case "timeout":
					timeouts++
				case "error":
					failures++
				case "non_public":
					skipped++
				}
			}
			switch {
			case timeouts > 0 && timeouts == len(row.Rounds):
				score = r["image_dns_timeout"]
			case timeouts+failures > 0:
				score = r["image_dns_error"]
			case skipped > 0:
				score = r["image_dns_skipped"]
			default:
				score = r["image_dns_no_ip"]
			}
		}
		table.Rows = append(table.Rows, [3]string{name, score, duration})
	}
	return table
}

// StepInfo explains measurements that can look like failures even when
// the connection worked. The window, console and report use the same text.
func StepInfo(t *locales.Texts, s probe.Step) string {
	switch {
	case s.Facts["br.status"] == "empty":
		return t.Diagnoses["browser_empty"].Explain
	case s.Facts["transfer.quic"] == "true":
		return locales.Fill(t.SiteDiagnosis("quic_transfer", s.Facts).Explain, s.Facts)
	case s.ID == "activity" && s.Facts["app.marks"] != "":
		return locales.Fill(t.App["mark_count"], map[string]string{"n": s.Facts["app.marks"]})
	case s.ID == "browser" && s.Facts["br.status"] == "ok":
		return t.Note(s.Facts, s.Status == "warn" || s.Status == "fail" || s.Status == "error")
	case s.ID == "tls" && s.Status == "ok" && s.Facts["tls.status"] == "ok" && s.Facts["tls.alt"] == "ok":
		return t.Report["dns_verified"]
	case s.ID == "quic" && s.Status == "skip" && s.Facts["quic.offered"] == "false":
		return t.Report["quic_optional"]
	}
	return ""
}

// StepTime omits skipped steps and imported records, as the window does.
func StepTime(t *locales.Texts, s probe.Step) string {
	if s.Status == "skip" || s.ID == "own" || s.ID == "record" || s.ID == "activity" {
		return ""
	}
	return fmt.Sprintf(" (%d %s)", s.Ms, t.Report["ms"])
}

// writeSteps writes each step with what it checks and its facts.
func writeSteps(w func(string, ...any), t *locales.Texts, steps []probe.Step) {
	r := t.Report
	w("\n## %s\n", r["steps"])
	for i, s := range steps {
		st := t.Steps[s.ID]
		w("\n### %d. %s %s%s\n\n%s\n\n", i+1, st.Name, t.Status[s.Status], StepTime(t, s), st.What)
		if info := StepInfo(t, s); info != "" {
			w("%s\n\n", info)
		}
		for _, k := range slices.Sorted(maps.Keys(s.Facts)) {
			w("- `%s`: %s\n", k, s.Facts[k])
		}
	}
}
