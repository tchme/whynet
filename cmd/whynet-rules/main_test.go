package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"whynet/internal/rulepack"
)

func TestPrepareAndSeal(t *testing.T) {
	now := time.Unix(1800000000, 0)
	dir := t.TempDir()
	msg := filepath.Join(dir, "message.json")
	sig := filepath.Join(dir, "message.sig")
	out := filepath.Join(dir, "rules.json")
	src := filepath.Join("..", "..", "rules")
	prepare := []string{"prepare", "-dir", src, "-revision", "12", "-days", "2", "-out", msg}
	if err := run(prepare, now); err != nil {
		t.Fatal(err)
	}
	if err := run(prepare, now); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwriting a message must fail", err)
	}
	body, err := os.ReadFile(msg)
	if err != nil {
		t.Fatal(err)
	}
	pub, sign, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	seal := []string{"seal", "-message", msg, "-signature", sig, "-key", hex.EncodeToString(pub), "-out", out}
	for _, invalid := range [][]byte{make([]byte, 65), ed25519.Sign(sign, append(body, '\n'))} {
		if err := os.WriteFile(sig, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if err := run(seal, now); err == nil {
			t.Fatal("invalid signature accepted")
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("output exists after failure")
		}
	}
	if err := os.WriteFile(sig, ed25519.Sign(sign, body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(seal, now); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	base, _, err := rulepack.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	c, err := rulepack.Verify(raw, pub, now, base)
	if err != nil || c.Revision != 12 || c.Expires.Sub(c.Issued) != 48*time.Hour {
		t.Fatal("unexpected package", err)
	}
}

func TestRejectInvalidArguments(t *testing.T) {
	out := filepath.Join(t.TempDir(), "bad")
	for _, args := range [][]string{nil, {"prepare"}, {"prepare", "-revision", "4294967296", "-out", out}, {"prepare", "-revision", "1", "-days", "181", "-out", out}, {"seal", "-out", out}} {
		if err := run(args, time.Now()); err == nil {
			t.Fatal(args)
		}
	}
}
