package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Only the picker receives these fields. Never include a SteamGame in AppResult.
type SteamGame struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type steamMeta struct{ id, name, kind, icon, hero string }

var (
	steamShard = regexp.MustCompile(`(?i)^appinfo_[0-9a-f]{2}\.vdf$`)
	steamHero  = regexp.MustCompile(`^([a-f0-9]{40}/)?library_hero\.jpg$`)
)

func ValidSteamID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 32)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == id
}

func steamPath() string {
	procs, err := listProcs()
	if err != nil {
		return ""
	}
	for _, p := range procs {
		if !p.System && strings.EqualFold(p.Exe, "steam.exe") {
			path := procPath(p.PID)
			if localDrive(path) && strings.EqualFold(filepath.Base(path), "steam.exe") {
				return filepath.Dir(path)
			}
		}
	}
	return ""
}

// Bound both the parser's work and the caller's wait for local filesystem I/O.
func steamTask[T any](ctx context.Context, limit time.Duration, f func(context.Context) T) (zero T) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ch := make(chan T, 1)
	go func() {
		defer close(ch)
		defer func() { recover() }()
		if ctx.Err() == nil {
			ch <- f(ctx)
		}
	}()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		return zero
	}
}

func SteamGames(ctx context.Context) []SteamGame {
	return steamTask(ctx, 4*time.Second, func(ctx context.Context) []SteamGame {
		r := openSteam(steamPath())
		if r == nil {
			return nil
		}
		defer r.root.Close()
		return r.games(ctx)
	})
}

func (r *steamReader) games(ctx context.Context) []SteamGame {
	names := map[string]string{}
	for _, d := range r.entries(filepath.Join("appcache", "librarycache"), 12000) {
		if d.IsDir() && ValidSteamID(d.Name()) {
			names[d.Name()] = ""
		}
	}
	r.readCatalog(ctx, func(m steamMeta) bool {
		if _, ok := names[m.id]; ok || m.kind == "game" || m.kind == "demo" || m.kind == "application" {
			names[m.id] = m.name
		}
		return len(names) >= 15000
	})
	out := make([]SteamGame, 0, len(names))
	for id, name := range names {
		out = append(out, SteamGame{id, name})
	}
	slices.SortFunc(out, func(a, b SteamGame) int {
		if a.Name == b.Name {
			return strings.Compare(a.ID, b.ID)
		}
		if a.Name == "" {
			return 1
		}
		if b.Name == "" {
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (r *steamReader) readCatalog(ctx context.Context, visit func(steamMeta) bool) {
	left := int64(96 << 20)
	read := func(path string, limit int64) bool {
		if ctx.Err() != nil || left <= 0 {
			return true
		}
		f, err := r.root.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > min(left, limit) || fi.Size() < 16 {
			return false
		}
		left -= fi.Size()
		data, err := io.ReadAll(io.LimitReader(f, fi.Size()))
		if err != nil {
			return false
		}
		return parseSteamCatalog(ctx, data, visit)
	}
	for _, e := range r.entries(filepath.Join("appcache", "appinfo"), 300) {
		if steamShard.MatchString(e.Name()) && read(filepath.Join("appcache", "appinfo", e.Name()), 8<<20) {
			return
		}
	}
	read(filepath.Join("appcache", "appinfo.vdf"), left)
}

// Steam's v42 shards have a table of records, then shared keys, then one
// payload per record. v41 stores the shared keys at the end of one file.
// Only read bounded binary KeyValues under appinfo/common. Unknown formats
// fall back to numeric IDs from librarycache or manual entry.
func parseSteamCatalog(ctx context.Context, b []byte, visit func(steamMeta) bool) bool {
	u32 := func(p []byte) int { return int(binary.LittleEndian.Uint32(p)) }
	if len(b) < 16 {
		return false
	}
	switch u32(b) {
	case 0x0756442a:
		if len(b) < 44 {
			return false
		}
		n, k := u32(b[16:]), u32(b[24:])
		if n > 16000 || k > 100000 {
			return false
		}
		b = b[44:]
		sizes := make([]int, 0, n)
		for range n {
			if len(b) < 16 {
				return false
			}
			size, extra := u32(b[8:]), u32(b[12:])
			if size < 20 || extra > len(b)-16 {
				return false
			}
			sizes = append(sizes, size)
			b = b[16+extra:]
		}
		keys, payload := steamKeys(b, k)
		for _, size := range sizes {
			if ctx.Err() != nil || size > len(payload) {
				return false
			}
			if m := steamCommon(payload[20:size], keys); ValidSteamID(m.id) && visit(m) {
				return true
			}
			payload = payload[size:]
		}
	case 0x07564429:
		offset := binary.LittleEndian.Uint64(b[8:])
		if offset < 16 || offset > uint64(len(b)-4) {
			return false
		}
		keys, _ := steamKeys(b[offset+4:], u32(b[offset:]))
		b = b[16:offset]
		for len(b) >= 68 && u32(b) != 0 && ctx.Err() == nil {
			size := u32(b[4:]) + 8
			if size < 68 || size > len(b) {
				return false
			}
			if m := steamCommon(b[68:size], keys); ValidSteamID(m.id) && visit(m) {
				return true
			}
			b = b[size:]
		}
	}
	return false
}

func steamKeys(b []byte, n int) ([]string, []byte) {
	if n > 100000 || n > len(b) {
		return nil, nil
	}
	keys := make([]string, n)
	for i := range keys {
		k := bytes.IndexByte(b, 0)
		if k < 0 || k > 2048 {
			return nil, nil
		}
		keys[i] = string(b[:k])
		b = b[k+1:]
	}
	return keys, b
}

func steamCommon(b []byte, keys []string) (m steamMeta) {
	var path [24]string
	depth := 0
	for nodes := 0; nodes < 24000 && len(b) > 0; nodes++ {
		kind := b[0]
		b = b[1:]
		if kind == 8 {
			if depth == 0 {
				return
			}
			if depth == 2 && path[1] == "common" {
				return
			}
			depth--
			continue
		}
		if len(b) < 4 || depth >= len(path) {
			return
		}
		index := int(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if index >= len(keys) {
			return
		}
		key := keys[index]
		if depth == 0 && key != "appinfo" {
			return
		}
		switch kind {
		case 0:
			path[depth] = key
			depth++
		case 1:
			n := bytes.IndexByte(b, 0)
			if n < 0 {
				return
			}
			value := b[:n]
			b = b[n+1:]
			if depth < 2 || path[1] != "common" || n > 256 || !utf8.Valid(value) {
				continue
			}
			v := string(value)
			switch {
			case depth == 2 && key == "name":
				m.name = strings.TrimSpace(v)
			case depth == 2 && key == "type":
				m.kind = strings.ToLower(v)
			case depth == 2 && key == "icon" && steamHash.MatchString(v):
				m.icon = strings.ToLower(v)
			case depth >= 4 && (path[2] == "library_assets_full" || path[2] == "library_assets") && path[3] == "library_hero" && steamHero.MatchString(v):
				if m.hero == "" || key == "english" {
					m.hero = v
				}
			}
		case 2, 3, 4, 6:
			if len(b) < 4 {
				return
			}
			if depth == 1 && key == "appid" && kind == 2 {
				m.id = strconv.FormatUint(uint64(binary.LittleEndian.Uint32(b)), 10)
			}
			b = b[4:]
		case 7, 10:
			if len(b) < 8 {
				return
			}
			b = b[8:]
		default:
			return
		}
	}
	return
}
