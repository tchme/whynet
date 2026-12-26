package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The response body makes the file large without changing the five measured requests.
func syntheticHAR(t testing.TB, size int) string {
	t.Helper()
	const entry = `{"request":{"method":"GET","url":"https://site.example/page?q=private"},"response":{"status":200`
	start := `{"log":{"entries":[` + strings.Repeat(entry+`}},`, 4) + entry + `,"content":{"text":"`
	const end = `"}}}]}}`
	path := filepath.Join(t.TempDir(), "sample.har")
	if err := os.WriteFile(path, []byte(start+strings.Repeat("x", size-len(start)-len(end))+end), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadHARFile(t *testing.T) {
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	const size = 64 << 10
	path := syntheticHAR(t, size)
	info, err := a.ReadHARFile(path)
	if err != nil || info.Site != "site.example" || info.Requests != 5 || a.ownRec.PageURL != "https://site.example/page" {
		t.Fatalf("import: %+v, %v", info, err)
	}
	prev := a.ownRec
	if err := os.Truncate(path, size-1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadHARFile(path); err == nil || err.Error() != a.t.UI["own_not"] || a.ownRec != prev {
		t.Fatalf("truncated import: %v", err)
	}
}

func BenchmarkReadHARFile(b *testing.B) {
	a, err := NewApp()
	if err != nil {
		b.Fatal(err)
	}
	for _, size := range []int{64 << 10, 8 << 20, 32 << 20} {
		b.Run(fmt.Sprintf("%dKiB", size>>10), func(b *testing.B) {
			path := syntheticHAR(b, size)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				if info, err := a.ReadHARFile(path); err != nil || info.Requests != 5 {
					b.Fatalf("import: %+v, %v", info, err)
				}
			}
		})
	}
}
