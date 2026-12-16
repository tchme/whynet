package rulepack

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"whynet/internal/localfile"
	"whynet/rules"
)

const endpoint = "https://example.com/v1.json"

func (f fixture) store(t *testing.T) *Store {
	t.Helper()
	return New(f.base, filepath.Join(t.TempDir(), "pack", "rules.json"), hex.EncodeToString(f.key), endpoint)
}

func (f fixture) candidate(t *testing.T, s *Store, n uint32) Candidate {
	t.Helper()
	c, err := s.Inspect(f.signed(t, n), State{}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDisabledBuildNeverReadsOrWrites(t *testing.T) {
	f := makeFixture(t)
	key := hex.EncodeToString(f.key)
	path := filepath.Join(t.TempDir(), "rules.json")
	for _, tc := range [][2]string{{"", endpoint}, {"ff", endpoint}, {strings.Repeat("0", 64), endpoint}, {key, ""}, {key, "https://example.com/"}, {key, "https://example.com/r?abc"}, {key, "http://example.com/r"}, {key, "https://user@example.com/r"}, {key, "https://127.0.0.1/r"}, {key, "https://example.com:42/v1"}} {
		s := New(f.base, path, tc[0], tc[1])
		st := s.Load(f.now)
		if s.Provider() != "" || st.Revision != 0 || st.Warning || len(st.Site) == 0 {
			t.Fatal("bad config enabled")
		}
		if _, err := s.Check(t.Context(), st); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
		if _, err := s.Install(st, Candidate{}, f.now); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("disabled build created state")
	}
}

func TestInstallAndRollback(t *testing.T) {
	f := makeFixture(t)
	s := f.store(t)
	start := s.Load(f.now)
	old := f.candidate(t, s, 1)
	first, err := s.Install(start, old, f.now)
	if err != nil || first.Revision != 1 || first.Previous != 0 {
		t.Fatal(err)
	}
	f.message.Site[0], f.message.Site[1] = f.message.Site[1], f.message.Site[0]
	newer := f.candidate(t, s, 2)
	if _, err := s.Install(start, newer, f.now); !errors.Is(err, ErrChanged) {
		t.Fatal("outdated window", err)
	}
	release, err := localfile.Lock(s.path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Install(first, newer, f.now)
	release()
	if err == nil || s.Load(f.now).Revision != 1 {
		t.Fatal("wrote while locked")
	}
	second, err := s.Install(first, newer, f.now)
	if err != nil || second.Revision != 2 || second.Previous != 1 {
		t.Fatal(err)
	}
	facts := map[string]string{"local.net": "none", "dns.system": "nxdomain", "dns.doh": "nxdomain"}
	if v := rules.Match(s.Load(f.now).Site, facts); v.ID != "no_such_site" || v.Revision != 2 {
		t.Fatal(v)
	}
	if _, err := s.Rollback(first, f.now); !errors.Is(err, ErrChanged) {
		t.Fatal("stale rollback", err)
	}
	back, err := s.Rollback(second, f.now)
	if err != nil || back.Revision != 1 || back.Highest != 2 || back.Previous != 0 || rules.Match(back.Site, facts).ID != "no_internet" {
		t.Fatal(err)
	}
	if _, err := s.Inspect(newer.raw, back, f.now); !errors.Is(err, ErrCurrent) {
		t.Fatal("rolled back version offered again", err)
	}
	builtin, err := s.Rollback(back, f.now)
	if err != nil || builtin.Revision != 0 || builtin.Highest != 2 || s.Load(f.now).Highest != 2 {
		t.Fatal(err)
	}
	for _, c := range []Candidate{old, newer} {
		if _, err := s.Install(builtin, c, f.now); !errors.Is(err, ErrCurrent) {
			t.Fatal("replay", err)
		}
	}
	if got, err := s.Install(builtin, f.candidate(t, s, 3), f.now); err != nil || got.Revision != 3 || got.Previous != 0 {
		t.Fatal(err)
	}
}

func TestCacheAndExpiry(t *testing.T) {
	f := makeFixture(t)
	s := f.store(t)
	first := f.candidate(t, s, 1)
	st, err := s.Install(s.Load(f.now), first, f.now)
	if err != nil || !st.ValidAt(f.now) || st.ValidAt(f.now.Add(-time.Hour)) || st.ValidAt(f.now.Add(time.Hour)) {
		t.Fatal("validity", err)
	}
	later := f.now.Add(90 * time.Minute)
	if loaded := s.Load(later); !loaded.Warning || loaded.Revision != 0 || loaded.Highest != 1 || len(loaded.Site) == 0 {
		t.Fatal("did not fall back on expiration")
	}
	if _, err := s.Install(s.Load(later), f.candidate(t, s, 2), later); !errors.Is(err, ErrTime) {
		t.Fatal("installed expired update", err)
	}
	f.message.Expires = f.now.Add(3 * time.Hour).Unix()
	second, err := s.Install(st, f.candidate(t, s, 2), f.now)
	if err != nil || second.Previous != 1 {
		t.Fatal(err)
	}
	if _, err := s.Rollback(second, later); !errors.Is(err, ErrChanged) {
		t.Fatal("silently replaced expired rollback target", err)
	}
	fresh := s.Load(later)
	if fresh.Previous != 0 || fresh.Revision != 2 {
		t.Fatal("expired rollback offered")
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	var d cache
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d.Current[9] ^= 1
	damaged, _ := json.Marshal(d)
	if err := os.WriteFile(s.path, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if loaded := s.Load(f.now); !loaded.Warning || loaded.Revision != 0 || loaded.Highest != 2 {
		t.Fatal("trusted damaged local copy")
	}
	for _, raw := range [][]byte{[]byte("{"), []byte(`{"schema":2,"highest":1}`), make([]byte, maxCache+1)} {
		if err := os.WriteFile(s.path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		st := s.Load(f.now)
		if !st.Warning || st.Revision != 0 {
			t.Fatal("read corrupt cache")
		}
		if _, err := s.Install(st, f.candidate(t, s, 3), f.now); !errors.Is(err, ErrCache) {
			t.Fatal(err)
		}
		got, err := os.ReadFile(s.path)
		if err != nil || !bytes.Equal(raw, got) {
			t.Fatal("overwrote corrupt file")
		}
	}
}

func TestCheckOnlyFetchesStaticBundle(t *testing.T) {
	f := makeFixture(t)
	f.now = time.Now().Add(-time.Minute)
	f.message.Issued, f.message.Expires = f.now.Unix(), f.now.Add(time.Hour).Unix()
	raw := f.signed(t, 1)
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.Host != "example.com" || r.ContentLength != 0 || r.Header.Get("Cookie") != "" || r.Referer() != "" {
			t.Error("unexpected request")
		}
		switch r.RequestURI {
		case "/v1.json":
			w.Write(raw)
		case "/large":
			w.Write(make([]byte, maxEnvelope+1))
		case "/redirect":
			http.Redirect(w, r, "/v1.json", 302)
		default:
			t.Error("unexpected URL", r.RequestURI)
		}
	}))
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	defer tr.CloseIdleConnections()
	s := f.store(t)
	s.transport = tr
	st := s.Load(f.now)
	got, err := s.Check(t.Context(), st)
	if err != nil || got.Revision != 1 || s.Load(f.now).Revision != 0 {
		t.Fatal("download must not apply", err)
	}
	for _, path := range []string{"/large", "/redirect"} {
		s.feed.Path = path
		if _, err := s.Check(t.Context(), st); err == nil {
			t.Fatal(path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Check(ctx, st); err == nil || requests.Load() != 3 {
		t.Fatal("cancellation or redirects", err)
	}
}
