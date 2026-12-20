package probe

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// LibrarySummary is the only persistent part of a library recording. Game
// IDs and local filenames live in the private index until the next run.
type LibrarySummary struct {
	Status   string        `json:"status"`
	Games    int           `json:"games"`
	Changes  int           `json:"changes"`
	Selected bool          `json:"selected,omitempty"`
	Events   []SteamChange `json:"events,omitempty"`
}
type libraryNotice struct {
	at                    time.Time
	id, asset, kind, name string
}
type LibraryIndex struct {
	dir     string
	from    time.Time
	games   map[string][]libraryNotice
	summary LibrarySummary
}
type libraryRead struct {
	status  string
	notices []libraryNotice
}
type LibraryCapture struct {
	dir    string
	cancel context.CancelFunc
	result chan libraryRead
}

func WatchLibrary(ctx context.Context) *LibraryCapture {
	dir := steamTask(ctx, 2*time.Second, func(context.Context) string { return steamPath() })
	return watchLibraryDir(ctx, dir)
}

func watchLibraryDir(ctx context.Context, dir string) *LibraryCapture {
	if dir == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &LibraryCapture{dir: dir, cancel: cancel, result: make(chan libraryRead, 1)}
	ready := make(chan bool, 1)
	go func() {
		r := libraryRead{status: "failed"}
		defer func() {
			if recover() != nil {
				r.status = "partial"
			}
			c.result <- r
			close(ready)
		}()
		watchLibraryChanges(ctx, dir, ready, &r)
	}()
	select {
	case ok := <-ready:
		if ok {
			return c
		}
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
	cancel()
	return nil
}
func (c *LibraryCapture) Close() {
	if c != nil {
		c.cancel()
	}
}
func (c *LibraryCapture) Finish(from, end time.Time) *LibraryIndex {
	l := &LibraryIndex{from: from, games: map[string][]libraryNotice{}, summary: LibrarySummary{Status: "failed"}}
	if c == nil {
		return l
	}
	c.Close()
	select {
	case r := <-c.result:
		l.dir = c.dir
		l.summary.Status = r.status
		for _, e := range r.notices {
			if e.at.Before(from) || e.at.After(end) {
				continue
			}
			group := l.games[e.id]
			if len(group) >= maxAppEvents || len(group) == 0 && len(l.games) >= 1500 {
				l.summary.Status = "partial"
				continue
			}
			if len(group) > 0 {
				tail := group[len(group)-1]
				if tail.name == e.name && tail.kind == e.kind && e.at.Sub(tail.at) < 100*time.Millisecond {
					continue
				}
			}
			l.games[e.id] = append(group, e)
			l.summary.Changes++
		}
		l.summary.Games = len(l.games)
	case <-time.After(750 * time.Millisecond):
	}
	return l
}
func (l *LibraryIndex) Summary() *LibrarySummary { v := l.summary; return &v }

func (l *LibraryIndex) ChangedIDs() []string {
	var ids []string
	if l != nil {
		for id := range l.games {
			ids = append(ids, id)
		}
		// Put the games touched most recently first, including after a
		// language switch or another selection from this recording.
		slices.SortFunc(ids, func(a, b string) int {
			x, y := l.games[a], l.games[b]
			if len(x) > 0 && len(y) > 0 {
				if byTime := y[len(y)-1].at.Compare(x[len(x)-1].at); byTime != 0 {
					return byTime
				}
			}
			return strings.Compare(a, b)
		})
	}
	return ids
}

// A local selection reads images now, never treating their current state as
// a snapshot from before the recording. No network request is made.
func (l *LibraryIndex) Select(ctx context.Context, id string) (*LibrarySummary, *SteamArtwork) {
	if l == nil || l.summary.Status == "failed" || !ValidSteamID(id) {
		return nil, nil
	}
	selection := steamTask(ctx, 4*time.Second, func(ctx context.Context) *SteamSelection {
		r := openSteam(l.dir)
		if r == nil {
			return nil
		}
		defer r.root.Close()
		m := steamMeta{id: id}
		r.readCatalog(ctx, func(x steamMeta) bool {
			if x.id == id {
				m = x
				return true
			}
			return false
		})
		return &SteamSelection{dir: l.dir, meta: m, icon: steamFile{state: "unknown"}, hero: steamFile{state: "unknown"}}
	})
	if selection == nil {
		return nil, nil
	}
	v := l.Summary()
	v.Selected = true
	for _, e := range l.games[id] {
		if e.asset == "icon" && selection.meta.icon != "" && e.name != strings.ToLower(selection.meta.icon)+".jpg" {
			continue
		}
		if e.asset == "hero" && selection.meta.hero != "" && e.name != strings.ToLower(selection.meta.hero) {
			continue
		}
		v.Events = append(v.Events, SteamChange{AtS: sec(e.at.Sub(l.from)), Asset: e.asset, Kind: e.kind})
	}
	return v, selection.Finish(ctx, false)
}

// Windows needs a separate overlapped handle. Verify the file identity
// against the confined directory handle before listening to the subtree.
func libraryHandle(dir string) (windows.Handle, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	sub := filepath.Join("appcache", "librarycache")
	f, err := root.Open(sub)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var want, got windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &want); err != nil {
		return 0, err
	}
	name, err := windows.UTF16PtrFromString(filepath.Join(dir, sub))
	if err != nil {
		return 0, err
	}
	const flags = windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OVERLAPPED | windows.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := windows.CreateFile(name, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return 0, err
	}
	if windows.GetFileInformationByHandle(h, &got) != nil || got.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || got.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		got.VolumeSerialNumber != want.VolumeSerialNumber || got.FileIndexHigh != want.FileIndexHigh || got.FileIndexLow != want.FileIndexLow || got.FileIndexHigh|got.FileIndexLow == 0 {
		windows.CloseHandle(h)
		return 0, os.ErrPermission
	}
	return h, nil
}

func watchLibraryChanges(ctx context.Context, dir string, ready chan<- bool, r *libraryRead) {
	h, err := libraryHandle(dir)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return
	}
	defer windows.CloseHandle(event)
	buf := make([]byte, 64<<10)
	var ov windows.Overlapped
	var pins runtime.Pinner
	pins.Pin(&buf[0])
	pins.Pin(&ov)
	defer pins.Unpin()
	started := false
	for ctx.Err() == nil {
		ov = windows.Overlapped{HEvent: event}
		if windows.ResetEvent(event) != nil {
			r.status = "partial"
			return
		}
		const filter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_DIR_NAME
		err = windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, filter, nil, &ov, 0)
		if err != nil && err != windows.ERROR_IO_PENDING {
			if started {
				r.status = "partial"
			}
			return
		}
		if !started {
			r.status = "recorded"
			started = true
			ready <- true
		}
		var n uint32
		for {
			state, waitErr := windows.WaitForSingleObject(event, 60)
			if waitErr == nil && state == windows.WAIT_OBJECT_0 {
				break
			}
			if ctx.Err() != nil || waitErr != nil || state != uint32(windows.WAIT_TIMEOUT) {
				// Windows can complete concurrently with cancellation. Drain the
				// pending operation before unpinning either of its buffers.
				_ = windows.CancelIoEx(h, &ov)
				_ = windows.GetOverlappedResult(h, &ov, &n, true)
				if ctx.Err() == nil {
					r.status = "partial"
				}
				return
			}
		}
		if windows.GetOverlappedResult(h, &ov, &n, true) != nil || n == 0 || int(n) > len(buf) {
			r.status = "partial"
			return
		}
		if !r.parse(buf[:n], time.Now()) {
			r.status = "partial"
			return
		}
	}
}

func (r *libraryRead) parse(b []byte, at time.Time) bool {
	for len(b) >= 12 {
		next := int(binary.LittleEndian.Uint32(b))
		action := binary.LittleEndian.Uint32(b[4:])
		n := int(binary.LittleEndian.Uint32(b[8:]))
		if n == 0 || n%2 != 0 || n > len(b)-12 {
			return false
		}
		if n <= 512 {
			w := make([]uint16, n/2)
			for i := range w {
				w[i] = binary.LittleEndian.Uint16(b[12+i*2:])
			}
			if e, ok := libraryFile(windows.UTF16ToString(w), action); ok {
				if len(r.notices) >= 8192 {
					return false
				}
				e.at = at
				r.notices = append(r.notices, e)
			}
		}
		if next == 0 {
			return true
		}
		if next < 12+n || next > len(b) || next%4 != 0 {
			return false
		}
		b = b[next:]
	}
	return false
}
func libraryFile(path string, action uint32) (libraryNotice, bool) {
	id, name, ok := strings.Cut(strings.ToLower(filepath.ToSlash(path)), "/")
	if !ok || !ValidSteamID(id) {
		return libraryNotice{}, false
	}
	x := libraryNotice{id: id, name: name}
	switch {
	case strings.HasSuffix(name, ".jpg") && steamHash.MatchString(strings.TrimSuffix(name, ".jpg")):
		x.asset = "icon"
	case steamHero.MatchString(name):
		x.asset = "hero"
	default:
		return libraryNotice{}, false
	}
	switch action {
	case windows.FILE_ACTION_ADDED, windows.FILE_ACTION_RENAMED_NEW_NAME:
		x.kind = "appeared"
	case windows.FILE_ACTION_MODIFIED:
		x.kind = "changed"
	case windows.FILE_ACTION_REMOVED, windows.FILE_ACTION_RENAMED_OLD_NAME:
		x.kind = "removed"
	default:
		return libraryNotice{}, false
	}
	return x, true
}
