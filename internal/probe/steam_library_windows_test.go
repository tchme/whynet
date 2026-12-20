package probe

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestLibraryRealWindowsNotifications(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "appcache", "librarycache")
	for _, id := range []string{"423566", "742011"} {
		if err := os.MkdirAll(filepath.Join(cache, id), 0700); err != nil {
			t.Fatal(err)
		}
	}
	rec := watchLibraryDir(t.Context(), dir)
	if rec == nil {
		t.Fatal("failed to open directory watcher")
	}
	defer rec.Close()
	start := time.Now()
	icon := strings.Repeat("a", 40) + ".jpg"
	put := func(id, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cache, id, name), []byte("not an actual image"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("423566", icon)
	put("742011", "library_hero.jpg")
	put("742011", "personal-info.txt")
	time.Sleep(250 * time.Millisecond)
	idx := rec.Finish(start, time.Now())
	if idx.summary.Status != "recorded" || idx.summary.Games != 2 || idx.summary.Changes < 2 {
		t.Fatalf("capture %+v", idx.summary)
	}
	v, a := idx.Select(t.Context(), "423566")
	if v == nil || !v.Selected || len(v.Events) == 0 || v.Events[0].Asset != "icon" || v.Events[0].Kind != "appeared" || a.Icon.Before != "unknown" || a.Icon.State != "invalid" {
		t.Fatal(v, a)
	}
	other, b := idx.Select(t.Context(), "742011")
	if other == nil || len(other.Events) == 0 || other.Events[0].Asset != "hero" || b.Hero.Remote != "" {
		t.Fatal(other, b)
	}
	raw, _ := json.Marshal([]any{v, a, other, b, idx})
	for _, s := range []string{icon, "423566", "742011", "personal-info", ".jpg", dir} {
		if strings.Contains(string(raw), s) {
			t.Fatal("private value in summary", s)
		}
	}
	if s, _ := idx.Select(t.Context(), `..\423566`); s != nil {
		t.Fatal("accepted nonnumeric input")
	}
}
func TestLibraryParserBounds(t *testing.T) {
	for _, s := range []string{`123\notes.txt`, `123\..\library_hero.jpg`, `1\short.jpg`, `x\library_hero.jpg`, `2\library_hero.jpg.exe`} {
		if _, ok := libraryFile(s, windows.FILE_ACTION_MODIFIED); ok {
			t.Error(s)
		}
	}
	var r libraryRead
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b[8:], 1024)
	if r.parse(b, time.Now()) || r.parse(b[:6], time.Now()) {
		t.Fatal("parsed truncated record")
	}
	if v := (*LibraryCapture)(nil).Finish(time.Now(), time.Now()); v.Summary().Status != "failed" {
		t.Fatal(v)
	}
}
