// Command whynet-rules prepares a diagnosis update for offline signing and
// verifies a detached signature before writing the publishable file.
package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"whynet/internal/rulepack"
)

func main() {
	if err := run(os.Args[1:], time.Now()); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, now time.Time) error {
	if len(args) == 0 || args[0] != "prepare" && args[0] != "seal" {
		return errors.New("usage: whynet-rules prepare|seal -help")
	}
	fs := flag.NewFlagSet("whynet-rules "+args[0], flag.ContinueOnError)
	out := fs.String("out", "", "new output file (required)")
	var dir, message, signature, key string
	var revision, days uint64
	if args[0] == "prepare" {
		fs.StringVar(&dir, "dir", "rules", "rule source directory")
		fs.Uint64Var(&revision, "revision", 0, "positive revision number (required)")
		fs.Uint64Var(&days, "days", 30, "validity in days (1 to 180)")
	} else {
		fs.StringVar(&message, "message", "", "exact file produced by prepare")
		fs.StringVar(&signature, "signature", "", "detached 64-byte Ed25519 signature")
		fs.StringVar(&key, "key", "", "32-byte public key in hex")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *out == "" || fs.NArg() != 0 {
		return errors.New("provide -out and no positional arguments")
	}
	base, _, err := rulepack.Embedded()
	if err != nil {
		return err
	}
	var raw []byte
	if args[0] == "prepare" {
		if revision == 0 || revision > math.MaxUint32 || days < 1 || days > 180 {
			return errors.New("expected -revision 1..4294967295 and -days 1..180")
		}
		raw, err = rulepack.Prepare(dir, uint32(revision), now, now.Add(time.Duration(days)*24*time.Hour), base)
	} else {
		pub, decodeErr := hex.DecodeString(key)
		if message == "" || signature == "" || decodeErr != nil || len(pub) != ed25519.PublicKeySize {
			return errors.New("provide -message, -signature and -key (hex public key)")
		}
		raw, err = rulepack.SealFiles(message, signature, pub, now, base)
	}
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(*out)
	}
	return err
}
