// Package rulepack updates the ordering and matching of known diagnoses.
// Repair actions, probes, destinations and user-facing text always come from the executable.
package rulepack

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"whynet/internal/probe"
	"whynet/rules"
)

const (
	format      = "whynet.diagnoses.v1"
	maxMessage  = 256 << 10
	maxEnvelope = 384 << 10
	maxValidity = 180 * 24 * time.Hour
)

var (
	ErrInvalid   = errors.New("invalid or incompatible diagnosis rules")
	ErrSignature = errors.New("invalid diagnosis rules signature")
	ErrTime      = errors.New("diagnosis rules outside validity period")
)

// Catalog is one complete set. Never mix revisions across modes.
type Catalog struct {
	Site, Live, App, Sites []rules.Rule
	Revision               uint32
	Issued, Expires        time.Time
}

func Embedded() (Catalog, probe.Markers, error) {
	var c Catalog
	var m probe.Markers
	var err error
	if c.Site, m, err = rules.Load(); err != nil {
		return Catalog{}, m, err
	}
	if c.Live, err = rules.LoadLive(); err != nil {
		return Catalog{}, m, err
	}
	if c.App, err = rules.LoadApp(); err != nil {
		return Catalog{}, m, err
	}
	if c.Sites, err = rules.LoadSites(); err != nil {
		return Catalog{}, m, err
	}
	return c, m, nil
}

// The signed document has no general Rule fields for health repairs.
type entry struct {
	ID         string         `json:"id" yaml:"id"`
	Confidence string         `json:"confidence" yaml:"confidence"`
	When       map[string]any `json:"when" yaml:"when"`
}

type document struct {
	Format   string  `json:"format"`
	Revision uint32  `json:"revision"`
	Issued   int64   `json:"issued"`
	Expires  int64   `json:"expires"`
	Site     []entry `json:"site"`
	Live     []entry `json:"live"`
	App      []entry `json:"app"`
	Sites    []entry `json:"sites"`
}

type envelope struct {
	Message   []byte `json:"message"`
	Signature []byte `json:"signature"`
}

// Prepare is for the offline publisher. Sign the returned bytes exactly.
func Prepare(dir string, revision uint32, issued, expires time.Time, base Catalog) ([]byte, error) {
	d := document{Format: format, Revision: revision, Issued: issued.Unix(), Expires: expires.Unix()}
	for file, dst := range map[string]*[]entry{"diagnoses.yaml": &d.Site, "live.yaml": &d.Live, "app.yaml": &d.App, "sites.yaml": &d.Sites} {
		b, err := readFile(filepath.Join(dir, file), maxMessage)
		if err != nil {
			return nil, err
		}
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(dst); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, ErrInvalid
		}
	}
	msg, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if _, err := parse(msg, issued, base); err != nil {
		return nil, err
	}
	return msg, nil
}

// SealFiles reads bounded publisher inputs. Signature is the raw detached Ed25519 signature.
func SealFiles(messagePath, signaturePath string, key ed25519.PublicKey, now time.Time, base Catalog) ([]byte, error) {
	msg, err := readFile(messagePath, maxMessage)
	if err != nil {
		return nil, err
	}
	sig, err := readFile(signaturePath, ed25519.SignatureSize)
	if err != nil {
		return nil, err
	}
	return Seal(msg, sig, key, now, base)
}

// Seal packages a detached signature. The publishing tool never handles a private key.
func Seal(message, sig []byte, key ed25519.PublicKey, now time.Time, base Catalog) ([]byte, error) {
	if len(message) > maxMessage || len(sig) != ed25519.SignatureSize {
		return nil, ErrInvalid
	}
	raw, err := json.Marshal(envelope{message, sig})
	if err != nil {
		return nil, err
	}
	if _, err := Verify(raw, key, now, base); err != nil {
		return nil, err
	}
	return raw, nil
}

// Both downloaded and cached documents must pass this same verification.
func Verify(raw []byte, key ed25519.PublicKey, now time.Time, base Catalog) (Catalog, error) {
	var e envelope
	if len(raw) > maxEnvelope || len(key) != ed25519.PublicKeySize || !canonical(raw, &e) || len(e.Message) > maxMessage {
		return Catalog{}, ErrInvalid
	}
	if !ed25519.Verify(key, e.Message, e.Signature) {
		return Catalog{}, ErrSignature
	}
	return parse(e.Message, now, base)
}

// Round-tripping rejects duplicate, unknown and differently cased fields.
func canonical(raw []byte, v any) bool {
	if json.Unmarshal(raw, v) != nil {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && bytes.Equal(b, raw)
}

func parse(msg []byte, now time.Time, base Catalog) (Catalog, error) {
	var d document
	if len(msg) > maxMessage || !canonical(msg, &d) || d.Format != format || d.Revision == 0 {
		return Catalog{}, ErrInvalid
	}
	if d.Issued <= 0 || d.Issued > now.Unix() || d.Expires <= now.Unix() || d.Expires-d.Issued > int64(maxValidity/time.Second) {
		return Catalog{}, ErrTime
	}
	c := Catalog{Revision: d.Revision, Issued: time.Unix(d.Issued, 0).UTC(), Expires: time.Unix(d.Expires, 0).UTC()}
	for _, group := range []struct {
		name     string
		input    []entry
		standard []rules.Rule
		output   *[]rules.Rule
	}{
		{"site", d.Site, base.Site, &c.Site}, {"live", d.Live, base.Live, &c.Live}, {"app", d.App, base.App, &c.App}, {"sites", d.Sites, base.Sites, &c.Sites},
	} {
		compiled, err := compile(group.input, group.standard, d.Revision)
		if err != nil {
			return Catalog{}, fmt.Errorf("%s: %w", group.name, err)
		}
		*group.output = compiled
	}
	return c, nil
}

// Keep each mode within its embedded vocabulary, confidence ceiling and final fallback.
func compile(entries []entry, standard []rules.Rule, revision uint32) ([]rules.Rule, error) {
	if len(entries) == 0 || len(standard) == 0 || len(entries) > 2*len(standard) {
		return nil, ErrInvalid
	}
	high := map[string]bool{}
	known := map[string]map[string]bool{}
	for _, r := range standard {
		high[r.ID] = high[r.ID] || r.Confidence == "high"
		for k, v := range r.When {
			if known[k] == nil {
				known[k] = map[string]bool{}
			}
			for _, value := range values(v) {
				known[k][fmt.Sprint(value)] = true
			}
		}
	}
	fallback := standard[len(standard)-1]
	covered := map[string]bool{}
	out := make([]rules.Rule, 0, len(entries))
	for i, r := range entries {
		ceiling, ok := high[r.ID]
		if !ok || r.Confidence != "likely" && (r.Confidence != "high" || !ceiling) || r.When == nil {
			return nil, ErrInvalid
		}
		if i == len(entries)-1 {
			if len(r.When) != 0 || r.ID != fallback.ID || r.Confidence != fallback.Confidence {
				return nil, ErrInvalid
			}
		} else if len(r.When) == 0 {
			return nil, ErrInvalid
		}
		positive := false
		for k, raw := range r.When {
			choices := values(raw)
			_, list := raw.([]any)
			if len(choices) == 0 || len(choices) > len(known[k]) {
				return nil, ErrInvalid
			}
			seen := map[string]bool{}
			for _, choice := range choices {
				switch choice.(type) {
				case string, bool, float64:
				default:
					return nil, ErrInvalid
				}
				s := fmt.Sprint(choice)
				if !known[k][s] || seen[s] || list && strings.HasPrefix(s, "!") {
					return nil, ErrInvalid
				}
				seen[s] = true
				positive = positive || !strings.HasPrefix(s, "!")
			}
		}
		// The built-in app_ok rule is the sole negative-only condition.
		if len(r.When) > 0 && !positive && !(r.ID == "app_ok" && len(r.When) == 1 && r.When["app.checked"] == "!0") {
			return nil, ErrInvalid
		}
		covered[r.ID] = true
		out = append(out, rules.Rule{ID: r.ID, Confidence: r.Confidence, When: r.When, Revision: revision})
	}
	if len(covered) != len(high) {
		return nil, ErrInvalid
	}
	return out, nil
}

func values(v any) []any {
	if xs, ok := v.([]any); ok {
		return xs
	}
	return []any{v}
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBounded(f, limit)
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrInvalid
	}
	return b, nil
}
