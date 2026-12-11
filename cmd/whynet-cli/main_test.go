package main

import (
	"os"
	"testing"
)

func TestSaveReportPreservesPreviousFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, text := range []string{"first", "second", "third"} {
		if err := saveReport("check.md", text); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"check.md": "first", "check-2.md": "second", "check-3.md": "third"} {
		if got, err := os.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
