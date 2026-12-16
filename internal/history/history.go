// Package history stores a bounded, opt-in history of site checks on this PC.
package history

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"whynet/internal/domain"
	"whynet/internal/probe"
	"whynet/internal/report"
)

const (
	MaxEntries   = 100
	MaxFavorites = 20
	maxBytes     = 1 << 20
	version      = 1
)

var (
	ErrFull    = errors.New("favorites full")
	ErrInvalid = errors.New("invalid or incompatible site history")
	identifier = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
)

type Store struct{ Path string }

type Data struct {
	Version   int      `json:"version"`
	Enabled   bool     `json:"enabled"`
	Favorites []string `json:"favorites,omitempty"`
	Entries   []Entry  `json:"entries,omitempty"` // newest first
}

type Entry struct {
	Host    string             `json:"host"`
	Page    string             `json:"page"`
	Summary report.SiteSummary `json:"summary"`
}

// Only the canonical host is readable. Never persist search terms, credentials,
// fragments, personal browser sessions or HAR data, even as a hash.
func Page(input string) string {
	if strings.ContainsAny(input, "?#@") {
		return ""
	}
	host, path, err := probe.Target(input)
	if err != nil || !domain.Site(host) {
		return ""
	}
	digest := sha256.Sum256([]byte(host + "\x00" + path))
	return hex.EncodeToString(digest[:])
}

func (d Data) Success(res *probe.Result) *report.SiteSummary {
	key := Page(res.Input)
	if key == "" {
		return nil
	}
	for _, e := range d.Entries {
		s := e.Summary
		if e.Page == key && e.Host == res.Host && s.Verdict.ID == "all_ok" && s.Browser && s.Load > 0 && s.Started.Before(res.Started) {
			return &s
		}
	}
	return nil
}

func (s Store) Read() (Data, error) {
	var d Data
	if s.Path == "" {
		return d, os.ErrNotExist
	}
	f, err := os.Open(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return Data{Version: version}, nil
	}
	if err != nil {
		return d, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return d, err
	}
	if len(b) > maxBytes || json.Unmarshal(b, &d) != nil || d.Version != version || len(d.Entries) > MaxEntries || len(d.Favorites) > MaxFavorites {
		return Data{}, ErrInvalid
	}
	for _, host := range d.Favorites {
		if !domain.Site(host) {
			return Data{}, ErrInvalid
		}
	}
	for _, e := range d.Entries {
		if !e.valid() {
			return Data{}, ErrInvalid
		}
	}
	return d, nil
}

// Never copy arbitrary saved strings into an exported comparison.
func (e Entry) valid() bool {
	s := e.Summary
	_, err := hex.DecodeString(e.Page)
	if !domain.Site(e.Host) || err != nil || len(e.Page) != 64 || s.Started.IsZero() || s.Saved || s.HAR || s.Visible ||
		!identifier.MatchString(s.Verdict.ID) || !identifier.MatchString(s.Verdict.Confidence) ||
		!slices.Contains([]string{"", "complete", "stall", "failed", "partial"}, s.Retry) {
		return false
	}
	for k, v := range s.Stages {
		if !slices.Contains([]string{"dns", "tcp", "tls", "http", "browser", "res"}, k) || !slices.Contains([]string{"ok", "warn", "fail", "skip", "error"}, v.Status) || v.Ms < 0 {
			return false
		}
	}
	return true
}

func (s Store) Record(r *probe.Result, summary report.SiteSummary) (Data, error) {
	key := Page(r.Input)
	if summary.Visible || summary.HAR || key == "" || r.Started.IsZero() {
		return s.Read()
	}
	// Nothing to create on first use, and no lock file while recording is off.
	if d, err := s.Read(); err != nil || !d.Enabled {
		return d, err
	}
	return s.change(func(d *Data) error {
		if d.Enabled {
			e := Entry{Host: r.Host, Page: key, Summary: summary}
			if !e.valid() {
				return ErrInvalid
			}
			d.Entries = append([]Entry{e}, d.Entries[:min(len(d.Entries), MaxEntries-1)]...)
		}
		return nil
	})
}

func (s Store) Enable(enable bool) (Data, error) {
	return s.change(func(d *Data) error { d.Enabled = enable; return nil })
}

func (s Store) Clear() (Data, error) {
	return s.change(func(d *Data) error { d.Entries = nil; return nil })
}

func (s Store) Favorite(host string, add bool) (Data, error) {
	if !domain.Site(host) {
		return Data{}, ErrInvalid
	}
	return s.change(func(d *Data) error {
		i := slices.Index(d.Favorites, host)
		switch {
		case add && i < 0:
			if len(d.Favorites) >= MaxFavorites {
				return ErrFull
			}
			d.Favorites = append(d.Favorites, host)
		case !add && i >= 0:
			d.Favorites = slices.Delete(d.Favorites, i, i+1)
		}
		return nil
	})
}

// Reload under the cross-process lock. A second window cannot resurrect cleared
// checks or overwrite a newer setting with its cached list.
func (s Store) change(edit func(*Data) error) (Data, error) {
	if s.Path == "" {
		return Data{}, os.ErrNotExist
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Data{}, err
	}
	unlock, err := lock(s.Path + ".lock")
	if err != nil {
		return Data{}, err
	}
	defer unlock()
	d, err := s.Read()
	if err != nil {
		return Data{}, err
	}
	if err := edit(&d); err != nil {
		return Data{}, err
	}
	b, err := json.Marshal(d)
	if err != nil || len(b) > maxBytes {
		return Data{}, ErrInvalid
	}
	f, err := os.CreateTemp(dir, "sites-*.tmp")
	if err != nil {
		return Data{}, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), s.Path)
	}
	if err != nil {
		return Data{}, err
	}
	return d, nil
}
