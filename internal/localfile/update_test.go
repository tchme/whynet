package localfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlySuccessfulEditsReplaceFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	create := func() ([]byte, error) { return []byte("first"), nil }
	if err := Update(path, create); err != nil {
		t.Fatal(err)
	}
	cancel := errors.New("cancel")
	if err := Update(path, func() ([]byte, error) {
		if got, err := os.ReadFile(path); err != nil || string(got) != "first" {
			t.Fatal("cannot read old state while editing", err)
		}
		called := false
		err := Update(path, func() ([]byte, error) {
			called = true
			return []byte("competing"), nil
		})
		if err == nil || called {
			t.Fatal("edit ran without lock")
		}
		return []byte("partial"), cancel
	}); !errors.Is(err, cancel) {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first" {
		t.Fatal("failed edit changed file", err)
	}
	if err := Update(path, func() ([]byte, error) { return []byte("second"), nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
		t.Fatal("could not replace previous data", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatal("temporary files left behind", err)
	}
}

func TestFailedReplacementCleansUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Update(path, func() ([]byte, error) { return []byte("new"), nil }); err == nil {
		t.Fatal("replaced a directory")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatal("temporary file left behind", err)
	}
}
