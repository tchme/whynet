package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"whynet/internal/inspect"
	"whynet/internal/live"
	"whynet/internal/probe"
	"whynet/rules"
)

const MaxArchiveSize = 16 << 20
const maxPreview = 256 << 10

var (
	ErrArchive    = errors.New("invalid WhyNet report")
	footerVersion = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(?:[-+][A-Za-z0-9.+-]{1,64})?$`)
	fieldID       = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)
	programName   = regexp.MustCompile(`(?i)^[\pL\pN _().+-]{1,116}\.exe$`)
)

// Archive is a read-only projection of an existing report. Never deserialize
// actions, repair plans, event handlers, paths or executable commands.
type Archive struct {
	kind, version, preview string
	truncated              bool
	saved                  archiveData
	repeat                 *Repeat
	gameHost               string
}

// Repeat pre-fills a form. No credentials, permissions or elevated switches
// are restored from a file, and starting the check is a separate user action.
type Repeat struct {
	Kind     string `json:"kind"`
	Target   string `json:"target"`
	Amount   int    `json:"amount"`
	Events   bool   `json:"events"`
	Library  bool   `json:"library"`
	Download bool   `json:"download"`
	Watch    bool   `json:"watch"`
}

type archiveData struct {
	Verdict  rules.Verdict             `json:"verdict"`
	Findings json.RawMessage           `json:"findings"`
	Sites    archiveMap[rules.Verdict] `json:"sites"`
	Check    struct {
		Started                time.Time `json:"started"`
		Kind, Input, Host, Exe string
		Seconds                float64
		Steps                  archiveList[archiveStep]
		Servers                archiveCount
		Activity               *struct {
			Marks      archiveCount
			Library    *struct{ Games, Changes int }
			Download   *struct{ Pauses archiveCount }
			Background bool
		}
		Combined *struct{ Events archiveCount }
		Links    archiveList[struct {
			ID, State  string
			Sent, Lost int
			Median     float64 `json:"median_ms"`
			Worst      float64 `json:"worst_ms"`
		}]
		Spikes int `json:"spikes_total"`
		Budget int `json:"budget_mib"`
		Phases archiveList[struct {
			Name, State string
			Pings       archiveMap[*struct {
				Median  float64 `json:"median_ms"`
				Lost    int
				Samples archiveCount `json:"samples_ms"`
			}]
		}]
		Monitor *struct {
			Minutes   int `json:"requested_minutes"`
			Seconds   int `json:"elapsed_s"`
			Samples   int
			Incidents archiveCount
			Slow      *int `json:"slow_count"`
		}
		Journal *struct {
			Hours   int
			Entries archiveCount
		}
		Service *struct {
			Host            string
			Success, Errors int
		}
		Series *struct {
			Host                         string
			Requested, Success, Timeouts int
			Attempts                     archiveCount
			Median                       int64 `json:"median_success_ms"`
			Worst                        int64 `json:"worst_ms"`
		}
	} `json:"check"`
	health []rules.Rule
}

type archiveStep struct {
	ID, Status string
	Ms         int64
	Facts      archiveMap[string]
}

// Bound the number of decoded rows even for a small input packed with
// empty JSON objects. Large traces and individual requests are not retained.
type archiveList[T any] []T
type archiveCount int
type archiveMap[T any] map[string]T

func (m *archiveMap[T]) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*m = nil
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return ErrArchive
	}
	fields := make(archiveMap[T])
	for n := 0; d.More(); n++ {
		if n >= 512 {
			return ErrArchive
		}
		name, err := d.Token()
		key, ok := name.(string)
		if !ok || err != nil || len(key) > 512 {
			return ErrArchive
		}
		var value T
		if d.Decode(&value) != nil {
			return ErrArchive
		}
		fields[key] = value
	}
	*m = fields
	return nil
}

func archiveRows(b []byte, limit int, read func(*json.Decoder) error) error {
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('[') {
		return ErrArchive
	}
	for d.More() {
		if limit <= 0 || read(d) != nil {
			return ErrArchive
		}
		limit--
	}
	return nil // the enclosing json.Unmarshal already validates the complete JSON
}
func (v *archiveList[T]) UnmarshalJSON(b []byte) error {
	*v = nil
	return archiveRows(b, 128, func(d *json.Decoder) error {
		var item T
		if err := d.Decode(&item); err != nil {
			return err
		}
		*v = append(*v, item)
		return nil
	})
}
func (n *archiveCount) UnmarshalJSON(b []byte) error {
	*n = 0
	return archiveRows(b, 20000, func(d *json.Decoder) error {
		(*n)++
		return d.Decode(new(json.RawMessage))
	})
}

// Accept both supported footer languages regardless of the current UI.
// The footer identifies the format, not a trusted author.
func ParseArchive(b []byte) (*Archive, error) {
	if len(b) > MaxArchiveSize || !utf8.Valid(b) {
		return nil, ErrArchive
	}
	s := strings.TrimSpace(strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff"))
	body, footer, ok := cutLast(s, "\n")
	if !ok || !strings.HasPrefix(body, "# ") {
		return nil, ErrArchive
	}
	prefix, version, _ := cutLast(footer, " ")
	if !footerVersion.MatchString(version) || !archiveFooters()[strings.ToLower(strings.TrimSpace(prefix))] {
		return nil, ErrArchive
	}
	body, fence, _ := cutLast(strings.TrimSpace(body), "\n")
	if fence != "````" && fence != "```" {
		return nil, ErrArchive
	}
	pre, raw, ok := cutLast(body, "\n"+fence+"json\n")
	if !ok {
		return nil, ErrArchive
	}
	a := &Archive{version: version}
	if json.Unmarshal([]byte(raw), &a.saved) != nil || !a.prepare() {
		return nil, ErrArchive
	}
	if i := strings.LastIndex(pre, "\n## "); i > 0 {
		pre = pre[:i]
	}
	if len(pre) > maxPreview {
		a.truncated = true
		pre = pre[:maxPreview]
		for !utf8.ValidString(pre) {
			pre = pre[:len(pre)-1]
		}
	}
	a.preview = strings.Clone(strings.TrimSpace(pre))
	return a, nil
}
func cutLast(s, sep string) (string, string, bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return "", "", false
}

func (a *Archive) prepare() bool {
	d := &a.saved
	c := &d.Check
	if c.Started.IsZero() || len(c.Input) > 8192 || len(c.Host) > 512 || len(c.Exe) > 260 || len(d.Sites) > 128 {
		return false
	}
	for _, step := range c.Steps {
		if !fieldID.MatchString(step.ID) || len(step.Facts) > 512 || step.Ms < 0 {
			return false
		}
		switch step.Status {
		case "ok", "fail", "warn", "error", "skip":
		default:
			return false
		}
	}
	r := &Repeat{Events: c.Combined != nil}
	a.repeat = r
	switch {
	case c.Kind != "":
		r.Kind = c.Kind
		switch c.Kind {
		case "journal":
			if c.Journal == nil {
				return false
			}
			r.Amount = c.Journal.Hours
		case "monitor":
			if c.Monitor == nil {
				return false
			}
			r.Amount = c.Monitor.Minutes
			if c.Service != nil {
				r.Target = inspect.ServerHost(c.Service.Host)
				if r.Target == "" {
					a.repeat = nil
				}
			}
		case "series":
			if c.Series == nil || c.Series.Attempts > 30 {
				return false
			}
			r.Amount, r.Target = c.Series.Requested, inspect.ServerHost(c.Series.Host)
		default:
			return false
		}
		if !(inspect.Options{Kind: r.Kind, Host: r.Target, Amount: r.Amount}).Valid() {
			a.repeat = nil
		}
	case d.Findings != nil:
		// Project only the saved finding labels. Never load repair instructions
		// or rule predicates from a report.
		var labels archiveList[struct{ ID, Kind, Area string }]
		if len(c.Steps) == 0 || json.Unmarshal(d.Findings, &labels) != nil {
			return false
		}
		d.Findings = nil
		for _, f := range labels {
			if !fieldID.MatchString(f.ID) {
				return false
			}
			d.health = append(d.health, rules.Rule{ID: f.ID, Kind: f.Kind, Area: f.Area})
		}
		r.Kind = "health"
	case d.Sites != nil:
		r.Kind = "sites"
		for k, v := range d.Sites {
			if len(k) > 253 || !fieldID.MatchString(v.ID) {
				return false
			}
		}
	case c.Budget != 0 && len(c.Phases) > 0:
		r.Kind, r.Amount = "load", c.Budget
		if !live.ValidLoadBudget(r.Amount) {
			a.repeat = nil
		}
	case c.Exe != "":
		r.Kind = "app"
		if !programName.MatchString(c.Exe) {
			a.repeat = nil
		} else {
			r.Target = c.Exe
		}
		if act := c.Activity; act != nil {
			r.Library = act.Library != nil && strings.EqualFold(c.Exe, "steam.exe")
			r.Download = act.Download != nil && !r.Library
			r.Watch = act.Background && !r.Download && !r.Library
		}
	case len(c.Links) > 0:
		r.Kind = "live"
		if c.Input != "" {
			a.gameHost, r.Target = gameRepeat(c.Input)
			if r.Target == "" {
				a.repeat = nil
			}
		}
	case c.Host != "" && len(c.Steps) > 0:
		r.Kind = "site"
		r.Target = siteRepeat(c.Input, c.Host)
		if r.Target == "" {
			a.repeat = nil
		}
	default:
		return false
	}
	a.kind = r.Kind
	return r.Kind == "health" || fieldID.MatchString(d.Verdict.ID)
}

// Compare the ping host, but keep a valid game port for the repeat form.
func gameRepeat(raw string) (host, target string) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2048 || strings.Contains(raw, "\\") {
		return "", ""
	}
	u, err := probe.ParseAddress(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		strings.HasPrefix(u.Host, "[") || strings.HasSuffix(u.Host, ":") {
		return "", ""
	}
	host, err = probe.GameHost(raw)
	if err != nil || host == "" || inspect.ServerHost(host) != host {
		return "", ""
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", ""
		}
		return host, host + ":" + strconv.FormatUint(n, 10)
	}
	return host, host
}

func samePage(a, b string) bool {
	left, p, err := probe.Target(a)
	right, q, otherErr := probe.Target(b)
	return err == nil && otherErr == nil && left == right && p == q
}

func siteRepeat(raw, host string) string {
	if raw == "" {
		raw = host
	}
	u, err := probe.ParseAddress(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.Contains(raw, "\\") {
		return ""
	}
	u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
	parsed, _, err := probe.Target(u.String())
	if err != nil || !strings.EqualFold(parsed, host) || inspect.ServerHost(host) != parsed {
		return ""
	}
	return u.String()
}
