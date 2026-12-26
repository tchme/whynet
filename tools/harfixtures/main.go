// Command harfixtures writes synthetic HAR inputs for WhyNet's import checks.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	out := flag.String("out", "", "new or empty output directory (required)")
	large := flag.Bool("large", false, "include 32 MiB, 200 MiB and 200 MiB + 1 byte records (allow 433 MiB)")
	flag.Parse()
	if *out == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := generate(*out, samples(*large)); err != nil {
		fmt.Fprintln(os.Stderr, "harfixtures:", err)
		os.Exit(1)
	}
}

type fixture struct {
	File     string `json:"file"`
	Bytes    int64  `json:"bytes"`
	SHA256   string `json:"sha256"`
	Requests int    `json:"requests"`
	Expected string `json:"expected"`
	Path     string `json:"path"`
}

func samples(large bool) []fixture {
	const page = "/har-check"
	set := []fixture{
		{File: "broken.har", Expected: "own_not", Path: page},
		{File: "empty.har", Expected: "own_empty", Path: page},
		{File: "short.har", Requests: 4, Expected: "own_few", Path: page},
		{File: "mixed.har", Requests: 7, Expected: "mixed", Path: page},
	}
	if large {
		set = append(set,
			fixture{File: "ok-32.har", Bytes: 32 << 20, Requests: 8, Expected: "clean", Path: "/another-page"},
			fixture{File: "max-200.har", Bytes: 200 << 20, Requests: 5, Expected: "clean", Path: page},
			fixture{File: "too-large.har", Bytes: 200<<20 + 1, Requests: 5, Expected: "own_big", Path: page},
		)
	}
	return set
}

func generate(dir string, set []fixture) error {
	if dir == "" {
		return fmt.Errorf("provide -out")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	if _, err = d.ReadDir(1); err == nil {
		return fmt.Errorf("%s is not empty", dir)
	} else if err != io.EOF {
		return err
	}

	rows := make([]fixture, 0, len(set))
	for _, f := range set {
		src, n, err := payload(f)
		if err != nil {
			return err
		}
		sum, err := save(root, f.File, n, src)
		if err != nil {
			return fmt.Errorf("%s: %w", f.File, err)
		}
		f.Bytes = n
		f.SHA256 = sum
		rows = append(rows, f)
	}
	manifest, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	_, err = save(root, "fixtures.json", int64(len(manifest)), bytes.NewReader(manifest))
	return err
}

// Match the byte order of the original synthetic window-test suite.
func page(path string, count int, mixed bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"log":{"version":"1.2","creator":{"name":"Synthetic local test","version":"1"},"pages":[{"id":"one","title":"https://example.com%s?private=HAR_PRIVATE_282#ignored","pageTimings":{"onContentLoad":1250}}],"entries":[`, path)
	for i := range count {
		if i > 0 {
			b.WriteByte(',')
		}
		name, kind, mime := fmt.Sprintf("/static%d.png", i), "image", "image/png"
		status, ms, wait, exception := 200, 61, 44, ""
		switch i {
		case 0:
			name, kind, mime = path, "document", "text/html"
		case 1:
			name, kind, mime = "/blocked.js", "script", "application/javascript"
			if mixed {
				status, exception = 0, `,"_error":"net::ERR_BLOCKED_BY_CLIENT"`
			}
		case 2:
			name, kind, mime = "/missing.css", "stylesheet", "text/css"
			if mixed {
				status = 404
			}
		case 3:
			name = "/slow.png"
			if mixed {
				ms, wait = 4600, 4510
			}
		}
		fmt.Fprintf(&b, `{"pageref":"one","time":%d,"_resourceType":%q,`, ms, kind)
		fmt.Fprintf(&b, `"request":{"method":"GET","url":"https://example.com%s?s=HAR_PRIVATE_282#part",`, name)
		b.WriteString(`"headers":[{"name":"X-Test","value":"HEADER_PRIVATE_282"}],"cookies":[{"name":"tester","value":"COOKIE_PRIVATE_282"}]},`)
		fmt.Fprintf(&b, `"response":{"status":%d,"content":{"text":"IGNORE_ME_282","mimeType":%q}%s},`, status, mime, exception)
		fmt.Fprintf(&b, `"timings":{"wait":%d,"receive":16}}`, wait)
	}
	b.WriteString(`]}}`)
	return b.String()
}

func payload(f fixture) (io.Reader, int64, error) {
	var body string
	if f.Expected == "own_not" {
		body = page(f.Path, 7, true)
		body = body[:len(body)-3]
	} else {
		body = page(f.Path, f.Requests, f.Expected == "mixed")
	}
	if f.Bytes == 0 {
		return strings.NewReader(body), int64(len(body)), nil
	}

	// Only the first response body changes. Stream the padding through a bounded buffer.
	head, tail, ok := strings.Cut(body, "IGNORE_ME_282")
	padding := f.Bytes - int64(len(head)+len(tail))
	if !ok || padding < 0 {
		return nil, 0, fmt.Errorf("cannot pad %s to %d bytes", f.File, f.Bytes)
	}
	return io.MultiReader(strings.NewReader(head), io.LimitReader(filler{}, padding), strings.NewReader(tail)), f.Bytes, nil
}

type filler struct{}

func (filler) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'z'
	}
	return len(p), nil
}

func save(root *os.Root, name string, size int64, src io.Reader) (string, error) {
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	info, err := out.Stat()
	if err == nil {
		// Reserve the requested length up front on non-sparse Windows volumes.
		// On sparse filesystems a later write or close can still fail.
		err = out.Truncate(size)
	}
	digest := sha256.New()
	if err == nil {
		var n int64
		n, err = io.Copy(io.MultiWriter(out, digest), src)
		if err == nil && n != size {
			err = fmt.Errorf("wrote %d bytes, want %d", n, size)
		}
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		if current, e := root.Lstat(name); e == nil && info != nil && os.SameFile(info, current) {
			_ = root.Remove(name)
		}
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}
