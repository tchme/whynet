package probe

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// SteamActivity never contains a log line, path, URL, account or game identifier.
// Times are when new lines were observed, not when an image appeared on screen.
type SteamActivity struct {
	Logs       int       `json:"logs"`
	JSLog      bool      `json:"js_log"`
	CEFLog     bool      `json:"cef_log"`
	LogGap     bool      `json:"log_gap,omitempty"`
	NetworkAtS []float64 `json:"network_at_s,omitempty"`
	TLSAtS     []float64 `json:"tls_at_s,omitempty"`
	DetailsAtS []float64 `json:"details_at_s,omitempty"`
	Folders    int       `json:"sampled_folders"`
	Icons      int       `json:"readable_icons"`
	Heroes     int       `json:"readable_heroes"`
	Before     int       `json:"files_predating_recording"`
	WorstMs    int64     `json:"slowest_header_ms"`
}

const (
	steamLogBytes  = 64 << 10
	steamMaxEvents = 120
	steamCacheDirs = 8
)

type steamLog struct {
	path    string
	file    os.FileInfo
	offset  int64
	partial []byte
}

type steamReader struct {
	root *os.Root
	logs []steamLog
	data SteamActivity
}

// Open only the selected installation. Pin an offset for each existing file and
// close handles between reads so that Steam can rotate its logs freely.
func openSteam(path string) *steamReader {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil
	}
	r := &steamReader{root: root}
	for _, name := range []string{"webhelper_js.txt", "cef_log.txt"} {
		path := filepath.Join("logs", name)
		if f, err := root.Stat(path); err == nil && f.Mode().IsRegular() {
			r.logs = append(r.logs, steamLog{path: path, file: f, offset: f.Size()})
			if name == "webhelper_js.txt" {
				r.data.JSLog = true
			} else {
				r.data.CEFLog = true
			}
		}
	}
	r.data.Logs = len(r.logs)
	return r
}

func (r *steamReader) poll(at float64) {
	for i := range r.logs {
		if !r.logs[i].read(r, at) {
			r.data.LogGap = true
		}
	}
}

func (r *steamReader) expire(from float64) {
	st := &r.data
	for _, times := range []*[]float64{&st.NetworkAtS, &st.TLSAtS, &st.DetailsAtS} {
		for len(*times) > 0 && (*times)[0] < from {
			*times = (*times)[1:]
		}
	}
}

func (l *steamLog) read(r *steamReader, at float64) bool {
	f, err := r.root.Open(l.path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if !os.SameFile(info, l.file) || info.Size() < l.offset {
		l.file, l.offset, l.partial = info, info.Size(), nil
		return false // no reliable boundary after rotation
	}
	n := info.Size() - l.offset
	if n == 0 {
		return true
	}
	if n > steamLogBytes {
		l.offset, l.partial = info.Size(), nil
		return false
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, l.offset); err != nil {
		return false
	}
	l.offset = info.Size()
	buf = append(l.partial, buf...)
	for {
		line, rest, ok := bytes.Cut(buf, []byte{'\n'})
		if !ok {
			break
		}
		buf = rest
		// Chromium echoes JS errors in cef_log. Count each class in one file only.
		var times *[]float64
		switch filepath.Base(l.path) {
		case "webhelper_js.txt":
			switch {
			case bytes.Contains(line, []byte("AxiosError: Network Error")):
				times = &r.data.NetworkAtS
			case bytes.Contains(line, []byte("Failed to load app details cache data for ")):
				times = &r.data.DetailsAtS
			}
		case "cef_log.txt":
			if bytes.Contains(line, []byte("ssl_client_socket_impl")) && bytes.Contains(line, []byte("handshake failed")) {
				times = &r.data.TLSAtS
			}
		}
		if times != nil {
			if len(*times) < steamMaxEvents {
				*times = append(*times, at)
			} else {
				r.data.LogGap = true
			}
		}
	}
	if len(buf) > 4096 {
		l.partial = nil
		return false
	}
	l.partial = bytes.Clone(buf)
	return true
}

var (
	steamAppDir = regexp.MustCompile(`^[0-9]{1,10}$`)
	steamHash   = regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)
)

// Sample a few local image headers once, after recording. Do not warm the cache
// during reproduction, enumerate the library, decode images or infer the chosen game.
func (r *steamReader) sampleCache(start time.Time) {
	base := filepath.Join("appcache", "librarycache")
	for _, id := range r.entries(base, 96) {
		if !id.IsDir() || !steamAppDir.MatchString(id.Name()) {
			continue
		}
		dir := filepath.Join(base, id.Name())
		r.data.Folders++
		icon, hero := false, false
		for _, f := range r.entries(dir, 32) {
			name := f.Name()
			if !icon && strings.HasSuffix(name, ".jpg") && steamHash.MatchString(strings.TrimSuffix(name, ".jpg")) {
				icon = r.image(filepath.Join(dir, name), start)
			}
			if !hero && name == "library_hero.jpg" {
				hero = r.image(filepath.Join(dir, name), start)
			}
			if !hero && f.IsDir() && steamHash.MatchString(name) {
				hero = r.image(filepath.Join(dir, name, "library_hero.jpg"), start)
			}
			if icon && hero {
				break
			}
		}
		if icon {
			r.data.Icons++
		}
		if hero {
			r.data.Heroes++
		}
		if r.data.Folders >= steamCacheDirs {
			break
		}
	}
}

func (r *steamReader) entries(path string, n int) []os.DirEntry {
	f, err := r.root.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	list, _ := f.ReadDir(n)
	return list
}

func (r *steamReader) image(path string, start time.Time) bool {
	before := time.Now()
	f, err := r.root.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	var head [3]byte
	if _, err = io.ReadFull(f, head[:]); err != nil || head != [3]byte{0xff, 0xd8, 0xff} {
		return false
	}
	r.data.WorstMs = max(r.data.WorstMs, time.Since(before).Milliseconds())
	if info.ModTime().Before(start) {
		r.data.Before++
	}
	return true
}
