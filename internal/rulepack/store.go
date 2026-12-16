package rulepack

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"whynet/internal/domain"
	"whynet/internal/localfile"
	"whynet/internal/probe"
)

// Set both at link time for builds that trust a publisher. No runtime override.
var PublicKeyHex, FeedURL string

var (
	ErrUnavailable = errors.New("rule updates unavailable")
	ErrCurrent     = errors.New("revision already installed or rolled back")
	ErrChanged     = errors.New("installed rules changed")
	ErrCache       = errors.New("could not read or save installed rules")
)

type Store struct {
	base      Catalog
	path      string
	key       ed25519.PublicKey
	feed      *url.URL
	transport http.RoundTripper
}

func Open() (*Store, probe.Markers, error) {
	base, m, err := Embedded()
	if err != nil {
		return nil, m, err
	}
	var path string
	if dir, err := os.UserCacheDir(); err == nil {
		path = filepath.Join(dir, "whynet", "rules-v1.json")
	}
	return New(base, path, PublicKeyHex, FeedURL), m, nil
}

func New(base Catalog, path, publicKey, endpoint string) *Store {
	s := &Store{base: base}
	key, err := hex.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize || bytes.Equal(key, make([]byte, ed25519.PublicKeySize)) || path == "" {
		return s
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || !domain.Site(u.Host) ||
		strings.ContainsAny(endpoint, "?#") || u.Path == "" || u.Path == "/" {
		return s
	}
	s.key, s.feed, s.path = key, u, path
	return s
}

func (s *Store) Provider() string {
	if s == nil || s.feed == nil {
		return ""
	}
	return s.feed.Host
}

// The disk copy contains signed envelopes only. The high-water mark survives a manual rollback.
type cache struct {
	Schema   int    `json:"schema"`
	Highest  uint32 `json:"highest"`
	Current  []byte `json:"current,omitempty"`
	Previous []byte `json:"previous,omitempty"`
}

const maxCache = 2 << 20

type State struct {
	Catalog
	Highest, Previous uint32
	Warning           bool
	fingerprint       [32]byte
}

func (s State) ValidAt(now time.Time) bool {
	return s.Revision == 0 || !now.Before(s.Issued) && now.Before(s.Expires)
}

// Load never needs the network. The embedded set is usable even with a broken cache.
func (s *Store) Load(now time.Time) State {
	state := State{Catalog: s.base}
	if s.feed == nil {
		return state
	}
	_, state, err := s.read(now)
	if err != nil {
		return State{Catalog: s.base, Warning: true}
	}
	return state
}

func (s *Store) read(now time.Time) (cache, State, error) {
	d, st := cache{Schema: 1}, State{Catalog: s.base}
	raw, err := readFile(s.path, maxCache)
	if errors.Is(err, os.ErrNotExist) {
		return d, st, nil
	}
	if err != nil || !canonical(raw, &d) || d.Schema != 1 || d.Highest == 0 || len(d.Current) == 0 && len(d.Previous) != 0 {
		return cache{}, State{}, ErrCache
	}
	st.Highest, st.fingerprint = d.Highest, sha256.Sum256(raw)
	if len(d.Current) == 0 {
		return d, st, nil
	}
	c, err := Verify(d.Current, s.key, now, s.base)
	if err != nil {
		st.Warning = true
		return d, st, nil
	}
	if c.Revision > d.Highest {
		return cache{}, State{}, ErrCache
	}
	st.Catalog = c
	if len(d.Previous) > 0 {
		if p, err := Verify(d.Previous, s.key, now, s.base); err == nil && p.Revision < c.Revision {
			st.Previous = p.Revision
		}
	}
	return d, st, nil
}

// Candidate stays in memory between verification and the user's confirmation.
type Candidate struct {
	Revision uint32
	raw      []byte
}

func (s *Store) Check(ctx context.Context, current State) (Candidate, error) {
	if s.Provider() == "" {
		return Candidate{}, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.feed.String(), nil)
	if err != nil {
		return Candidate{}, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: 8 * time.Second, Transport: s.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return Candidate{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Candidate{}, ErrUnavailable
	}
	raw, err := readBounded(res.Body, maxEnvelope)
	if err != nil {
		return Candidate{}, err
	}
	return s.Inspect(raw, current, time.Now())
}

func (s *Store) Inspect(raw []byte, current State, now time.Time) (Candidate, error) {
	c, err := Verify(raw, s.key, now, s.base)
	if err != nil {
		return Candidate{}, err
	}
	if c.Revision <= current.Highest {
		return Candidate{}, ErrCurrent
	}
	return Candidate{Revision: c.Revision, raw: bytes.Clone(raw)}, nil
}

func (s *Store) Install(current State, candidate Candidate, now time.Time) (State, error) {
	return s.commit(current, now, func(d *cache, loaded State) (Catalog, uint32, error) {
		c, err := Verify(candidate.raw, s.key, now, s.base)
		if err != nil {
			return Catalog{}, 0, err
		}
		if c.Revision != candidate.Revision || c.Revision <= loaded.Highest {
			return Catalog{}, 0, ErrCurrent
		}
		d.Previous = nil
		if loaded.Revision != 0 {
			d.Previous = d.Current
		}
		d.Current, d.Highest = candidate.raw, c.Revision
		return c, loaded.Revision, nil
	})
}

// Rollback only selects the previous verified revision or the built-in set.
// A target that expired after confirmation requires a fresh decision.
func (s *Store) Rollback(current State, now time.Time) (State, error) {
	return s.commit(current, now, func(d *cache, loaded State) (Catalog, uint32, error) {
		if loaded.Revision == 0 || loaded.Previous != current.Previous {
			return Catalog{}, 0, ErrChanged
		}
		c := s.base
		if loaded.Previous != 0 {
			var err error
			c, err = Verify(d.Previous, s.key, now, s.base)
			if err != nil {
				return Catalog{}, 0, err
			}
			d.Current = d.Previous
		} else {
			d.Current = nil
		}
		d.Previous = nil
		return c, 0, nil
	})
}

func (s *Store) commit(current State, now time.Time, edit func(*cache, State) (Catalog, uint32, error)) (State, error) {
	if s.Provider() == "" {
		return current, ErrUnavailable
	}
	var next State
	err := localfile.Update(s.path, func() ([]byte, error) {
		d, loaded, err := s.read(now)
		if err != nil {
			return nil, err
		}
		if loaded.fingerprint != current.fingerprint || loaded.Revision != current.Revision {
			return nil, ErrChanged
		}
		c, previous, err := edit(&d, loaded)
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(d)
		if err != nil || len(b) > maxCache {
			return nil, ErrCache
		}
		next = State{Catalog: c, Highest: d.Highest, Previous: previous, fingerprint: sha256.Sum256(b)}
		return b, nil
	})
	if err != nil {
		return current, err
	}
	return next, nil
}
