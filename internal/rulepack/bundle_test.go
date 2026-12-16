package rulepack

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"whynet/rules"
)

type fixture struct {
	key     ed25519.PublicKey
	sign    ed25519.PrivateKey
	base    Catalog
	now     time.Time
	message document
}

func makeFixture(t *testing.T) fixture {
	t.Helper()
	base, _, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{base: base, key: pub, sign: priv, now: time.Unix(1800000000, 0)}
	msg, err := Prepare(filepath.Join("..", "..", "rules"), 1, f.now, f.now.Add(time.Hour), base)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(msg, &f.message); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) signed(t *testing.T, seq uint32) []byte {
	t.Helper()
	d := f.message
	d.Revision = seq
	msg, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Seal(msg, ed25519.Sign(f.sign, msg), f.key, f.now, f.base)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSignedEmbedded(t *testing.T) {
	f := makeFixture(t)
	raw := f.signed(t, 4)
	c, err := Verify(raw, f.key, f.now, f.base)
	if err != nil || c.Revision != 4 {
		t.Fatal(err)
	}
	for _, test := range []struct{ updated, base []rules.Rule }{{c.Site, f.base.Site}, {c.Live, f.base.Live}, {c.App, f.base.App}, {c.Sites, f.base.Sites}} {
		if len(test.updated) != len(test.base) {
			t.Fatal("missing entries")
		}
		for _, in := range []map[string]string{{}, {"local.net": "none"}, {"http.status": "429", "tls.status": "ok"}, {"app.servers": "0", "app.udp": "off"}, {"live.too_short": "true"}} {
			a, b := rules.Match(test.updated, in), rules.Match(test.base, in)
			if a.ID != b.ID || a.Confidence != b.Confidence || a.Revision != 4 || b.Revision != 0 {
				t.Fatal(in, a, b)
			}
		}
	}
	for _, at := range []time.Time{f.now.Add(-time.Second), f.now.Add(time.Hour)} {
		if _, err := Verify(raw, f.key, at, f.base); !errors.Is(err, ErrTime) {
			t.Fatal(at, err)
		}
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := Verify(raw, other, f.now, f.base); !errors.Is(err, ErrSignature) {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{raw[:80], append([]byte(" "), raw...), make([]byte, maxEnvelope+1), []byte("{}")} {
		if _, err := Verify(invalid, f.key, f.now, f.base); err == nil {
			t.Fatal("bad envelope accepted")
		}
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	env.Message[len(env.Message)-5] ^= 1
	broken, _ := json.Marshal(env)
	if _, err := Verify(broken, f.key, f.now, f.base); !errors.Is(err, ErrSignature) {
		t.Fatal(err)
	}
	if _, err := Verify(raw, nil, f.now, f.base); err == nil {
		t.Fatal("missing trust key")
	}
}

func TestEvenSignedInputIsLimited(t *testing.T) {
	f := makeFixture(t)
	original, _ := json.Marshal(f.message)
	for name, edit := range map[string]func(*document){
		"schema":           func(d *document) { d.Format = "v2" },
		"revision":         func(d *document) { d.Revision = 0 },
		"indefinite":       func(d *document) { d.Expires = d.Issued + 365*86400 },
		"omitted mode":     func(d *document) { d.Sites = nil },
		"system fix":       func(d *document) { d.Site[0].ID = "health_proxy_dead" },
		"unknown fact":     func(d *document) { d.App[0].When["bogus"] = "true" },
		"empty match":      func(d *document) { d.Live[0].When = map[string]any{} },
		"missing fallback": func(d *document) { d.Site = d.Site[:len(d.Site)-1] },
		"arbitrary data":   func(d *document) { d.Site[0].When["local.net"] = "example.com" },
		"nested condition": func(d *document) { d.Site[0].When["local.net"] = []any{[]any{"none"}} },
		"confidence":       func(d *document) { d.Site[0].Confidence = "sure" },
		"negation":         func(d *document) { d.Site[0].When = map[string]any{"tls.status": "!ok"} },
	} {
		t.Run(name, func(t *testing.T) {
			var d document
			json.Unmarshal(original, &d)
			edit(&d)
			msg, _ := json.Marshal(d)
			if _, err := Seal(msg, ed25519.Sign(f.sign, msg), f.key, f.now, f.base); err == nil {
				t.Fatal("accepted invalid rules")
			}
		})
	}
	for _, field := range []string{`"health":[]`, `"revision":1`, `"url":"http://example.org"`} {
		msg := []byte("{" + field + "," + string(original[1:]))
		if _, err := Seal(msg, ed25519.Sign(f.sign, msg), f.key, f.now, f.base); err == nil {
			t.Fatal(field)
		}
	}
}
