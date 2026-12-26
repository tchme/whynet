package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
)

func read(t *testing.T, dir, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSmallSet(t *testing.T) {
	// SHA-256 values from the original synthetic window test, before this tool existed.
	want := map[string]string{
		"broken.har": "6ae7da0bcc22dda4d517c386473eb8527873ce62c8ba6ee00b6d1a56b48b8484",
		"empty.har":  "d34f004dd15d9a40e6eec0dc16035aadc61425c3dbaac7533a49a39c1f854fa1",
		"short.har":  "88b98e7a145d2680831d037413a640f1ae1764e455c603f455bec3fc601fc523",
		"mixed.har":  "0b4462f9c0e387e32c2dc1a900e20b91e4ea2ead93275a82b0ecffdbd6b701d7",
	}
	dir := filepath.Join(t.TempDir(), "empty space")
	other := t.TempDir()
	batch := samples(false)
	for _, dst := range []string{dir, other} {
		if err := generate(dst, batch); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dst)
		if err != nil || len(entries) != len(want)+1 {
			t.Fatalf("output: %v, %v", entries, err)
		}
	}
	manifest := read(t, dir, "fixtures.json")
	if !bytes.Equal(manifest, read(t, other, "fixtures.json")) {
		t.Fatal("manifest varies by location")
	}
	var rows []fixture
	if err := json.Unmarshal(manifest, &rows); err != nil {
		t.Fatal(err)
	}
	classes := map[string]string{"broken.har": "own_not", "empty.har": "own_empty", "short.har": "own_few", "mixed.har": "mixed"}
	counts := map[string]int{"short.har": 4, "mixed.har": 7}
	for _, row := range rows {
		data := read(t, dir, row.File)
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if sum != want[row.File] || sum != row.SHA256 || row.Bytes != int64(len(data)) || row.Path != "/har-check" || row.Expected != classes[row.File] || row.Requests != counts[row.File] {
			t.Errorf("wrong manifest row: %+v, computed SHA-256 %s", row, sum)
		}
		if !bytes.Equal(data, read(t, other, row.File)) {
			t.Errorf("%s varies by location", row.File)
		}
		delete(want, row.File)
	}
	if len(want) != 0 {
		t.Errorf("missing from manifest: %v", want)
	}
	mixed := read(t, dir, "mixed.har")
	broken := read(t, dir, "broken.har")
	if !bytes.Equal(broken, mixed[:len(mixed)-3]) || json.Valid(broken) {
		t.Error("broken must truncate mixed by three bytes")
	}
	for _, token := range []string{"net::ERR_BLOCKED_BY_CLIENT", `"status":404`, `"time":4600`} {
		if bytes.Count(mixed, []byte(token)) != 1 {
			t.Errorf("expected exactly one %s", token)
		}
	}
	for _, marker := range []string{"HAR_PRIVATE_282", "HEADER_PRIVATE_282", "COOKIE_PRIVATE_282", "IGNORE_ME_282"} {
		if !bytes.Contains(mixed, []byte(marker)) || bytes.Contains(manifest, []byte(marker)) {
			t.Errorf("bad placement of %s", marker)
		}
	}
}

func TestLargeSetWithSmallerBodies(t *testing.T) {
	cases := samples(true)
	if len(cases) != 7 {
		t.Fatalf("expected 7 files, got %d", len(cases))
	}
	lengths := map[string]int64{"ok-32.har": 32 << 20, "max-200.har": 200 << 20, "too-large.har": 200<<20 + 1}
	for i, size := range []int64{64 << 10, 96 << 10, 96<<10 + 1} {
		f := &cases[4+i]
		if f.Bytes != lengths[f.File] || f.Bytes == 0 {
			t.Fatalf("incorrect size: %+v", *f)
		}
		delete(lengths, f.File)
		f.Bytes = size
	}
	dir := t.TempDir()
	if err := generate(dir, cases); err != nil {
		t.Fatal(err)
	}
	var rows []fixture
	if err := json.Unmarshal(read(t, dir, "fixtures.json"), &rows); err != nil || len(rows) != 7 {
		t.Fatalf("manifest: %v, %v", rows, err)
	}
	for _, row := range rows[4:] {
		raw := read(t, dir, row.File)
		if row.Bytes != int64(len(raw)) || row.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
			t.Errorf("manifest: %+v", row)
		}
		var doc struct {
			Log struct {
				Entries []struct {
					Request  struct{ URL string }
					Response struct {
						Status  int
						Content struct{ Text string }
					}
				}
			}
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		path, count, expected := "/har-check", 5, "clean"
		if row.File == "ok-32.har" {
			path, count = "/another-page", 8
		}
		if row.File == "too-large.har" {
			expected = "own_big"
		}
		entries := doc.Log.Entries
		if row.Expected != expected || len(entries) != count || row.Requests != count || row.Path != path || !strings.HasPrefix(entries[0].Request.URL, "https://example.com"+path+"?") {
			t.Fatalf("wrong page or request count: %+v", row)
		}
		if len(entries[0].Response.Content.Text) < 60<<10 {
			t.Error("first body was not padded")
		}
		for _, e := range entries {
			if e.Response.Status != 200 {
				t.Error("expected a clean record")
			}
		}
	}
}

func TestRefuseExistingFiles(t *testing.T) {
	if err := generate("", samples(false)); err == nil {
		t.Fatal("missing destination accepted")
	}
	for _, name := range []string{"mixed.har", "fixtures.json", "unrelated.txt"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := generate(dir, samples(false)); err == nil {
			t.Errorf("accepted nonempty directory with %s", name)
		}
		if err := generate(filepath.Join(dir, name, "child"), samples(false)); err == nil {
			t.Error("accepted a regular file as a directory")
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || string(read(t, dir, name)) != "original" {
			t.Fatalf("modified output: %v, %v", entries, err)
		}
	}
}

func TestExclusiveWriteAndFailure(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := save(root, "one.har", 3, strings.NewReader("one")); err != nil {
		t.Fatal(err)
	}
	if _, err := save(root, "one.har", 3, strings.NewReader("two")); !errors.Is(err, os.ErrExist) {
		t.Errorf("collision: %v", err)
	}
	// Simulate ENOSPC during io.Copy without filling the machine's disk.
	src := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(syscall.ENOSPC))
	if _, err := save(root, "partial.har", 256, src); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("lost error: %v", err)
	}
	if _, err := save(root, "bad-size.har", -1, strings.NewReader("ignored")); err == nil {
		t.Error("could not detect allocation failure")
	}
	if _, err := save(root, "short.har", 256, strings.NewReader("partial")); err == nil {
		t.Error("incorrect length accepted")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || string(read(t, dir, "one.har")) != "one" {
		t.Fatalf("cleanup: %v, %v", entries, err)
	}
}

func TestRejectUndersizedTemplate(t *testing.T) {
	dir := t.TempDir()
	err := generate(dir, []fixture{{File: "does-not-fit.har", Path: "/har-check", Requests: 5, Bytes: 50}})
	if err == nil {
		t.Fatal("expected a padding error")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("published invalid fixtures: %v, %v", entries, err)
	}
}
