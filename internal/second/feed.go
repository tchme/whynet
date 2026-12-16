// Package second reads a static availability snapshot from an operator's network.
// Every query fetches exactly the same file. The target stays on the client.
package second

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"whynet/internal/domain"
)

const (
	Version  = 1
	MaxSites = 32
	maxBytes = 32 << 10
)

var (
	ErrMissing     = errors.New("site absent from status feed")
	ErrStale       = errors.New("status measurement is out of date")
	ErrUnavailable = errors.New("cannot read status feed")
)

type Feed struct {
	Version int           `json:"version"`
	Sites   []Observation `json:"sites"`
}

// Observation refers only to HEAD https://host/ without redirects.
type Observation struct {
	Host    string    `json:"host"`
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"` // reply, no_reply or skipped
	Code    int       `json:"code,omitempty"`
	Ms      int64     `json:"ms"`
}

type Source struct {
	endpoint  *url.URL
	transport http.RoundTripper
}

// Configure has no network side effects. An empty or invalid address disables the feature.
func Configure(raw string) *Source {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !domain.Site(u.Host) ||
		strings.ContainsAny(raw, "?#") || u.Path == "" || u.Path == "/" {
		return nil
	}
	return &Source{endpoint: u}
}

func (s *Source) Provider() string {
	if s == nil {
		return ""
	}
	return s.endpoint.Host
}

func (s *Source) Lookup(ctx context.Context, host string) (Observation, error) {
	if s == nil || !domain.Site(host) {
		return Observation{}, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint.String(), nil)
	if err != nil {
		return Observation{}, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: 6 * time.Second, Transport: s.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return Observation{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Observation{}, ErrUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil || len(body) > maxBytes {
		return Observation{}, ErrUnavailable
	}
	return match(body, host, time.Now())
}

func match(body []byte, host string, now time.Time) (Observation, error) {
	var f Feed
	if json.Unmarshal(body, &f) != nil || f.Version != Version || len(f.Sites) == 0 || len(f.Sites) > MaxSites {
		return Observation{}, ErrUnavailable
	}
	seen := make(map[string]bool, len(f.Sites))
	var found Observation
	for _, o := range f.Sites {
		if seen[o.Host] || !domain.Site(o.Host) || o.At.IsZero() || o.Ms < 0 || o.Ms > 30000 {
			return Observation{}, ErrUnavailable
		}
		seen[o.Host] = true
		switch o.Outcome {
		case "reply":
			if o.Code < 200 || o.Code > 599 {
				return Observation{}, ErrUnavailable
			}
		case "no_reply", "skipped":
			if o.Code != 0 {
				return Observation{}, ErrUnavailable
			}
		default:
			return Observation{}, ErrUnavailable
		}
		if o.Host == host {
			found = o
		}
	}
	if found.Host == "" {
		return Observation{}, ErrMissing
	}
	if age := now.Sub(found.At); age > 3*time.Minute || age < -30*time.Second {
		return Observation{}, ErrStale
	}
	found.At = found.At.UTC()
	return found, nil
}
