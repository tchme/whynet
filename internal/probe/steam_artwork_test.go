package probe

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func catalogFixture(version byte, hash string) []byte {
	keys := []string{"appinfo", "appid", "common", "name", "type", "icon", "library_assets_full", "library_hero", "image", "english"}
	u := binary.LittleEndian.AppendUint32
	entry := func(b []byte, typ byte, key uint32) []byte { return u(append(b, typ), key) }
	value := func(b []byte, key uint32, v string) []byte { return append(append(entry(b, 1, key), v...), 0) }
	p := entry(nil, 0, 0)
	p = u(entry(p, 2, 1), 2147483690)
	p = entry(p, 0, 2)
	p = value(p, 3, "Test Game")
	p = value(p, 4, "Game")
	p = value(p, 5, hash)
	p = entry(entry(entry(p, 0, 6), 0, 7), 0, 8)
	p = value(p, 9, hash+"/library_hero.jpg")
	p = append(p, 8, 8, 8, 8, 8, 8)
	keyBytes := []byte(strings.Join(keys, "\x00") + "\x00")
	b := make([]byte, 44)
	copy(b, []byte{version, 'D', 'V', 7, 1})
	if version == 41 {
		b = b[:16]
		b = binary.LittleEndian.AppendUint32(b, 2147483690)
		b = u(b, 60+uint32(len(p)))
		b = append(b, make([]byte, 60)...)
		b = append(b, p...)
		b = u(b, 0)
		binary.LittleEndian.PutUint64(b[8:], uint64(len(b)))
		return append(u(b, uint32(len(keys))), keyBytes...)
	}
	binary.LittleEndian.PutUint32(b[16:], 1)
	binary.LittleEndian.PutUint32(b[24:], uint32(len(keys)))
	b = append(b, make([]byte, 8)...)
	b = u(u(b, uint32(20+len(p))), 0)
	b = append(b, keyBytes...)
	b = append(b, make([]byte, 20)...)
	return append(b, p...)
}

func TestSteamCatalog(t *testing.T) {
	root := t.TempDir()
	hash := strings.Repeat("a", 40)
	for _, version := range []byte{41, 42} {
		b := catalogFixture(version, hash)
		for i := range b {
			parseSteamCatalog(t.Context(), b[:i], func(steamMeta) bool { return false })
		}
		var meta steamMeta
		parseSteamCatalog(t.Context(), b, func(m steamMeta) bool { meta = m; return true })
		if meta.name != "Test Game" || meta.id != "2147483690" || meta.hero != hash+"/library_hero.jpg" || meta.icon != hash {
			t.Fatalf("v%d %+v", version, meta)
		}
	}
	steamFixture(t, root, "appcache/appinfo/appinfo_af.vdf", string(catalogFixture(42, hash)))
	steamFixture(t, root, "appcache/librarycache/123/header.jpg", "")
	r := openSteam(root)
	defer r.root.Close()
	if games := r.games(t.Context()); len(games) != 2 || games[0].Name != "Test Game" || games[1].ID != "123" {
		t.Fatalf("games %+v", games)
	}
}

func steamJPEG(t *testing.T) string {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestSteamSelectedArtwork(t *testing.T) {
	root := t.TempDir()
	hash := strings.Repeat("a", 40)
	id := "2147483690"
	m := steamMeta{id: id, icon: hash, hero: hash + "/library_hero.jpg"}
	base := filepath.Join("appcache", "librarycache", id)
	steamFixture(t, root, filepath.Join(base, "library_hero.jpg"), "unrelated old file")
	path := steamFixture(t, root, filepath.Join(base, hash+".jpg"), "\xff\xd8\xff")
	r := openSteam(root)
	defer r.root.Close()
	i, h := r.selectedFiles(m)
	if i.state != "present" || h.state != "missing" {
		t.Fatal("wrong asset selected")
	}
	s := SteamSelection{meta: m, dir: root, icon: i, hero: h}
	steamFixture(t, root, filepath.Join(base, m.hero), steamJPEG(t))
	a := s.Finish(t.Context(), false)
	if a.Icon.State != "invalid" || a.Hero.Before != "missing" || a.Hero.State != "ok" || a.Hero.Width != 4 || a.Hero.Height != 3 || a.Hero.DecodeUS <= 0 || a.Hero.Remote != "" {
		t.Fatalf("art %+v", a)
	}
	raw, _ := json.Marshal(a)
	for _, private := range []string{id, root, hash, ".jpg", "librarycache"} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("identity leak")
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "\xff\xd8\xff" {
		t.Fatal("changed the cache")
	}
	steamFixture(t, root, filepath.Join(base, strings.Repeat("b", 40)+".jpg"), steamJPEG(t))
	i, h = r.selectedFiles(steamMeta{id: id})
	if i.state != "ambiguous" || h.state != "ambiguous" {
		t.Fatal("guessed between multiple versions")
	}
	for n := range 65 {
		steamFixture(t, root, filepath.Join(base, strconv.Itoa(n)+".txt"), "")
	}
	i, h = r.selectedFiles(steamMeta{id: id, icon: hash})
	if i.state != "present" || h.state != "unknown" || h.asset != "" {
		t.Fatal("incomplete listing used to infer an asset")
	}
}

func TestSteamCDN(t *testing.T) {
	file := strings.Repeat("a", 40) + ".jpg"
	for _, id := range []string{"", "0", "0001", "../1", "4294967296", "https://example.com", "2?x"} {
		if ValidSteamID(id) || steamAssetURL(id, file, true) != "" {
			t.Fatal(id)
		}
	}
	for _, s := range []string{"../library_hero.jpg", "library_hero.jpg?a", file + "/../../x", "https://example.com/", "unknown.jpg"} {
		if steamAssetURL("7", s, true) != "" || steamAssetURL("7", s, false) != "" {
			t.Fatal(s)
		}
	}
	if !strings.HasSuffix(steamAssetURL("7", file, true), "/7/"+file) || !strings.HasSuffix(steamAssetURL("7", "library_hero.jpg", false), "/7/library_hero.jpg") {
		t.Fatal("valid URL rejected")
	}
	data := steamJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Method != "GET" || r.ContentLength != 0 {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte(data))
		case "/r":
			http.Redirect(w, r, "/ok", 302)
		case "/big":
			w.Header().Set("Content-Length", "8500000")
		case "/invalid":
			w.Write([]byte("login page"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for path, state := range map[string]string{"/ok": "ok", "/big": "large", "/r": "http", "/invalid": "invalid", "/missing": "http"} {
		var x SteamImage
		x.remote(t.Context(), srv.Client().Transport, srv.URL+path)
		if x.Remote != state {
			t.Fatalf("%s %+v", path, x)
		}
	}
}
