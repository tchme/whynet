package probe

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func steamFixture(t *testing.T, root, rel, data string) string {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSteamNewLinesOnly(t *testing.T) {
	root := t.TempDir()
	js := steamFixture(t, root, "logs/webhelper_js.txt", "AxiosError: Network Error for a previous recording\n")
	cef := steamFixture(t, root, "logs/cef_log.txt", "ssl_client_socket_impl: handshake failed in the past\n")
	reader := openSteam(root)
	if reader == nil {
		t.Fatal("reader not available")
	}
	defer reader.root.Close()
	add := func(path, text string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(text)
		if e := f.Close(); err != nil || e != nil {
			t.Fatalf("append: %v, %v", err, e)
		}
	}
	reader.poll(0)
	add(js, "[date] SteamUI: ERROR: AxiosError: Network")
	reader.poll(1)
	if len(reader.data.NetworkAtS) != 0 {
		t.Fatal("partial or old line counted")
	}
	add(js, " Error https://private.invalid/?key=NEVER_EXPORT\r\nFailed to load app details cache data for 252950\r\n")
	add(cef, "[console] AxiosError: Network Error\nssl_client_socket_impl.cc(878)] handshake failed; net_error -101\n")
	reader.poll(2)
	reader.poll(3)
	d := reader.data
	if d.Logs != 2 || d.LogGap || !slices.Equal(d.NetworkAtS, []float64{2}) ||
		!slices.Equal(d.TLSAtS, []float64{2}) || !slices.Equal(d.DetailsAtS, []float64{2}) {
		t.Fatalf("counts %+v", d)
	}
	b, err := json.Marshal(AppActivity{Steam: &d})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private.invalid", "NEVER_EXPORT", "252950", "WebHelper", "Axios", "ssl_client", "logs/", filepath.Base(root)} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("private content in JSON: %s", b)
		}
	}
	if err := os.Rename(js, js+".old"); err != nil {
		t.Fatal(err)
	}
	steamFixture(t, root, "logs/webhelper_js.txt", "AxiosError: Network Error\n")
	reader.poll(4)
	add(js, strings.Repeat("x", steamLogBytes)+"\nAxiosError: Network Error\n")
	reader.poll(5)
	if !reader.data.LogGap || len(reader.data.NetworkAtS) != 1 {
		t.Errorf("rotation or overrun %+v", reader.data)
	}
	add(js, "AxiosError: Network Error\n")
	reader.poll(6)
	if !slices.Equal(reader.data.NetworkAtS, []float64{2, 6}) {
		t.Error("did not resume after gap")
	}
}

func TestSteamSampleBounded(t *testing.T) {
	const jpeg = "\xff\xd8\xff\xe0TEST"
	hash := strings.Repeat("a", 40)
	root := t.TempDir()
	base := "appcache/librarycache/"
	steamFixture(t, root, base+"111/"+hash+".jpg", jpeg)
	steamFixture(t, root, base+"111/library_hero.jpg", jpeg)
	steamFixture(t, root, base+"222/"+hash+"/library_hero.jpg", jpeg)
	steamFixture(t, root, base+"222/"+hash+".jpg", "not a jpeg")
	steamFixture(t, root, base+"private/"+hash+".jpg", jpeg)
	steamFixture(t, root, base+"222/header.jpg", jpeg)
	r := openSteam(root)
	if r == nil {
		t.Fatal("missing Steam root")
	}
	defer r.root.Close()
	r.sampleCache(time.Now().Add(time.Minute))
	if r.data.Folders != 2 || r.data.Icons != 1 || r.data.Heroes != 2 || r.data.Before != 3 || r.data.Logs != 0 {
		t.Fatalf("sample %+v", r.data)
	}
	for i := range 15 {
		steamFixture(t, root, fmt.Sprintf("%s%d/%s.jpg", base, 500+i, hash), jpeg)
	}
	r.data = SteamActivity{}
	r.sampleCache(time.Now().Add(-time.Hour))
	if r.data.Folders != steamCacheDirs || r.data.Before != 0 {
		t.Fatalf("sampling bounds %+v", r.data)
	}
	if openSteam(filepath.Join(root, "does-not-exist")) != nil {
		t.Error("missing directory read")
	}
}

func TestSteamSampleStaysInRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	steamFixture(t, outside, "webhelper_js.txt", "private\n")
	link := filepath.Join(root, "logs")
	if runtime.GOOS == "windows" {
		// Directory junctions work without the Create Symbolic Links privilege.
		if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Skipf("junction unavailable: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlink creation unavailable", err)
	}
	r := openSteam(root)
	if r == nil {
		t.Fatal("missing root")
	}
	defer r.root.Close()
	if len(r.logs) != 0 {
		t.Fatal("followed link outside selected installation")
	}
}
