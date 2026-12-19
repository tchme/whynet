package probe

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxSteamImage = 8 << 20

// Keep the identity, paths and filenames strictly outside the result, even
// when the caller uses raw JSON or disables masking.
type SteamSelection struct {
	meta       steamMeta
	dir        string
	icon, hero steamFile
}

type steamFile struct {
	path, asset, state string
	size               int64
	modified           time.Time
}

type SteamArtwork struct {
	Icon SteamImage `json:"icon"`
	Hero SteamImage `json:"hero"`
}

type SteamImage struct {
	Before   string `json:"before"`
	State    string `json:"state"`
	Changed  bool   `json:"changed,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	ReadUS   int64  `json:"read_us,omitempty"`
	DecodeUS int64  `json:"decode_us,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Remote   string `json:"remote,omitempty"`
	Status   int    `json:"http_status,omitempty"`
	RemoteMs int64  `json:"remote_ms,omitempty"`
}

// Read metadata only at the beginning. Decoding before the user reproduces a
// delay would warm the cache. Local checks never write to the Steam directory.
func BeginSteamGame(ctx context.Context, id string) *SteamSelection {
	if !ValidSteamID(id) {
		return nil
	}
	return steamTask(ctx, 3*time.Second, func(ctx context.Context) *SteamSelection {
		dir := steamPath()
		r := openSteam(dir)
		if r == nil {
			return nil
		}
		defer r.root.Close()
		s := &SteamSelection{dir: dir, meta: steamMeta{id: id}}
		r.readCatalog(ctx, func(m steamMeta) bool {
			if m.id != id {
				return false
			}
			s.meta.icon, s.meta.hero = m.icon, m.hero
			return true
		})
		s.icon, s.hero = r.selectedFiles(s.meta)
		return s
	})
}

func (r *steamReader) selectedFiles(m steamMeta) (icon, hero steamFile) {
	if !ValidSteamID(m.id) {
		return steamFile{state: "unknown"}, steamFile{state: "unknown"}
	}
	base := filepath.Join("appcache", "librarycache", m.id)
	// Prefer the assets named in Steam's metadata. A stale copy with a
	// different hash is not the selected image.
	find := func(name string) steamFile {
		f := steamFile{state: "missing", asset: name, path: filepath.Join(base, name)}
		fi, err := r.root.Stat(f.path)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil || !fi.Mode().IsRegular():
			f.state = "unreadable"
		default:
			f.state = "present"
			f.size = fi.Size()
			f.modified = fi.ModTime()
		}
		return f
	}
	if steamHash.MatchString(m.icon) {
		icon = find(m.icon + ".jpg")
	}
	if steamHero.MatchString(m.hero) {
		hero = find(m.hero)
	}
	if icon.state != "" && hero.state != "" {
		return
	}
	dir, err := r.root.Open(base)
	if err != nil {
		state := "unreadable"
		if errors.Is(err, os.ErrNotExist) {
			state = "missing"
		}
		if icon.state == "" {
			icon.state = state
		}
		if hero.state == "" {
			hero.state = state
		}
		return
	}
	defer dir.Close()
	const maxFiles = 64
	files, readErr := dir.ReadDir(maxFiles + 1)
	var icons, heroes []steamFile
	for _, e := range files {
		name := e.Name()
		switch {
		case !e.IsDir() && strings.HasSuffix(name, ".jpg") && steamHash.MatchString(strings.TrimSuffix(name, ".jpg")):
			icons = append(icons, find(name))
		case !e.IsDir() && name == "library_hero.jpg":
			heroes = append(heroes, find(name))
		case e.IsDir() && steamHash.MatchString(name):
			if f := find(name + "/library_hero.jpg"); f.state != "missing" {
				heroes = append(heroes, f)
			}
		}
	}
	pick := func(found []steamFile) steamFile {
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return steamFile{state: "unreadable"}
		}
		if len(files) > maxFiles {
			// A second version may be just outside the bounded listing.
			return steamFile{state: "unknown"}
		}
		switch len(found) {
		case 0:
			return steamFile{state: "missing"}
		case 1:
			return found[0]
		default:
			return steamFile{state: "ambiguous"}
		}
	}
	if icon.state == "" {
		icon = pick(icons)
	}
	if hero.state == "" {
		hero = pick(heroes)
	}
	return
}

func inspectImage(data []byte) (string, int, int) {
	if len(data) > maxSteamImage {
		return "large", 0, 0
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "unsupported", 0, 0
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return "invalid", 0, 0
	}
	if format != "jpeg" && format != "png" {
		return "unsupported", 0, 0
	}
	if cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 8_500_000 {
		return "large", 0, 0
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return "invalid", 0, 0
	}
	return "ok", cfg.Width, cfg.Height
}

func (r *steamReader) inspectLocal(before, after steamFile) SteamImage {
	im := SteamImage{Before: before.state, State: after.state, Bytes: after.size}
	if after.state != "present" {
		return im
	}
	im.Changed = before.state == "present" && (before.path != after.path || before.size != after.size || !before.modified.Equal(after.modified))
	if after.size > maxSteamImage {
		im.State = "large"
		return im
	}
	start := time.Now()
	f, err := r.root.Open(after.path)
	if err != nil {
		im.State = "unreadable"
		return im
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSteamImage+1))
	im.ReadUS = max(1, time.Since(start).Microseconds())
	if err != nil {
		im.State = "unreadable"
		return im
	}
	fi, err := f.Stat()
	if err != nil || int64(len(data)) != after.size || fi.Size() != after.size || !fi.ModTime().Equal(after.modified) {
		im.State = "changing"
		return im
	}
	start = time.Now()
	im.State, im.Width, im.Height = inspectImage(data)
	im.DecodeUS = max(1, time.Since(start).Microseconds())
	return im
}

// No URL comes from the UI, a log, or the VDF. Only a numeric ID and two
// allowlisted filename shapes can reach the two fixed HTTPS origins.
func steamAssetURL(id, asset string, icon bool) string {
	if !ValidSteamID(id) {
		return ""
	}
	if icon && strings.HasSuffix(asset, ".jpg") && steamHash.MatchString(strings.TrimSuffix(asset, ".jpg")) {
		return "https://cdn.cloudflare.steamstatic.com/steamcommunity/public/images/apps/" + id + "/" + asset
	}
	if !icon && steamHero.MatchString(asset) {
		return "https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/" + id + "/" + asset
	}
	return ""
}

func (im *SteamImage) remote(ctx context.Context, tr http.RoundTripper, url string) {
	defer func() {
		if recover() != nil {
			im.Remote = "failed"
		}
	}()
	if url == "" {
		im.Remote = "unknown"
		return
	}
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	defer func() { im.RemoteMs = max(1, time.Since(start).Milliseconds()) }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		im.Remote = "unknown"
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		im.Remote = "failed"
		return
	}
	defer resp.Body.Close()
	im.Status = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		im.Remote = "http"
		return
	}
	if resp.ContentLength > maxSteamImage {
		im.Remote = "large"
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSteamImage+1))
	if err != nil {
		im.Remote = "failed"
		return
	}
	im.Remote, _, _ = inspectImage(data)
}

func (s *SteamSelection) Finish(ctx context.Context, online bool) *SteamArtwork {
	unknown := SteamImage{Before: "unknown", State: "unknown"}
	if online {
		unknown.Remote = "unknown"
	}
	fallback := &SteamArtwork{Icon: unknown, Hero: unknown}
	if s == nil {
		return fallback
	}
	type pair struct {
		icon, hero steamFile
		result     SteamArtwork
	}
	p := steamTask(ctx, 3*time.Second, func(ctx context.Context) *pair {
		r := openSteam(s.dir)
		if r == nil {
			return nil
		}
		defer r.root.Close()
		i, h := r.selectedFiles(s.meta)
		return &pair{i, h, SteamArtwork{r.inspectLocal(s.icon, i), r.inspectLocal(s.hero, h)}}
	})
	if p == nil {
		return fallback
	}
	if online && ctx.Err() == nil {
		tr := &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
		defer tr.CloseIdleConnections()
		p.result.Icon.remote(ctx, tr, steamAssetURL(s.meta.id, p.icon.asset, true))
		p.result.Hero.remote(ctx, tr, steamAssetURL(s.meta.id, p.hero.asset, false))
	}
	return &p.result
}
