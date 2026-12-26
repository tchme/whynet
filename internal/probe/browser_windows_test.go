package probe

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestLauncherWindows(t *testing.T) {
	const pid = 731
	for _, tc := range []struct {
		name                                   string
		pid                                    uint32
		exited, exitOnList, exitOnVisit, first bool
		want                                   []windows.HWND
	}{
		{name: "already exited", pid: pid, exited: true},
		{name: "zero PID"},
		{name: "exit during enumeration", pid: pid, exitOnList: true},
		{name: "exit after first window", pid: pid, exitOnVisit: true, want: []windows.HWND{4}},
		{name: "first title", pid: pid, first: true, want: []windows.HWND{4}},
		{name: "close all owned", pid: pid, want: []windows.HWND{4, 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			live := !tc.exited
			list := func(id uint32) []windows.HWND {
				if !live || id != pid {
					t.Fatal("enumerated for a stale or unknown PID")
				}
				live = !tc.exitOnList
				return []windows.HWND{1, 2, 3, 4, 5}
			}
			owner := func(h windows.HWND, current *uint32) (uint32, error) {
				*current = pid
				switch h {
				case 1:
					*current = pid + 1 // window handle reused
				case 2:
					return 0, nil
				case 3:
					return 1, windows.ERROR_INVALID_WINDOW_HANDLE
				}
				return 1, nil
			}
			var visited []windows.HWND
			visitLauncherWindows(tc.pid, func() bool { return live }, list, owner, func(h windows.HWND) bool {
				visited = append(visited, h)
				live = !tc.exitOnVisit
				return tc.first
			})
			if !slices.Equal(visited, tc.want) {
				t.Fatalf("visited %v, want %v", visited, tc.want)
			}
		})
	}
}

// browserOf runs the test binary as a parent that starts a sleeping "browser" and says its pid. The
// returned handle to the browser is opened before the parent dies, so a reused pid cannot fool the test.
func browserOf(t *testing.T, word string) (parent *exec.Cmd, browser windows.Handle) {
	t.Helper()
	parent = exec.Command(os.Args[0], word)
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { parent.Process.Kill(); parent.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the parent said nothing: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the parent's pid line %q", line)
	}
	browser, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.TerminateProcess(browser, 1); windows.CloseHandle(browser) })
	return parent, browser
}

func ended(h windows.Handle, wait time.Duration) bool {
	r, _ := windows.WaitForSingleObject(h, uint32(wait.Milliseconds()))
	return r == windows.WAIT_OBJECT_0
}

// Killing whynet (no chance to clean up) ends the browser too; without the job it lives on.
func TestBrowserDiesWithParent(t *testing.T) {
	parent, browser := browserOf(t, "child-nojob-parent")
	parent.Process.Kill()
	if ended(browser, time.Second) {
		t.Fatal("control: the browser ended without a job")
	}
	parent, browser = browserOf(t, "child-job-parent")
	if ended(browser, 100*time.Millisecond) {
		t.Fatal("the browser ended before its parent did")
	}
	parent.Process.Kill()
	if !ended(browser, 5*time.Second) {
		t.Fatal("the browser outlived its killed parent")
	}
}

func TestReleaseEndsBrowser(t *testing.T) {
	cmd := exec.Command(os.Args[0], "child-sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	release := dieWithUs(cmd.Process)
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	select {
	case <-done:
		t.Fatal("ended before release")
	case <-time.After(200 * time.Millisecond):
	}
	release()
	release() // twice is fine
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("release did not end the browser")
	}
}

func TestSweepProfiles(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	hour := now.Add(-time.Hour)
	fill := func(name string, mtime time.Time) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(filepath.Join(dir, "Default"), 0o755)
		os.WriteFile(filepath.Join(dir, "Default", "Cookies"), []byte("x"), 0o644)
		os.Chtimes(dir, mtime, mtime) // after filling: writing a file changes the folder's time
		return dir
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	old, fresh, held := fill("whynet-browser-123", hour), fill("whynet-browser-124", now), fill("whynet-browser-125", hour)
	var keep []string // old, but not ours by name
	for _, n := range []string{"whynet-browser-abc", "whynet-browser-", "my-whynet-browser-123", "whynet-browser-123-copy"} {
		keep = append(keep, fill(n, hour))
	}
	file := filepath.Join(root, "whynet-browser-5") // a plain file with our name
	os.WriteFile(file, []byte("x"), 0o644)
	os.Chtimes(file, hour, hour)
	keep = append(keep, file)
	open, err := os.Open(filepath.Join(held, "Default", "Cookies")) // a browser still running in it
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()

	sweepProfiles(root, now)
	if exists(old) {
		t.Error("an old profile was not removed")
	}
	if !exists(fresh) {
		t.Error("a fresh profile was removed")
	}
	if !exists(held) {
		t.Error("a profile with an open file was removed")
	}
	for _, k := range keep {
		if !exists(k) {
			t.Errorf("%s was removed", filepath.Base(k))
		}
	}
	open.Close()
	sweepProfiles(root, now)
	if exists(held) {
		t.Error("the profile was not removed once its file was closed")
	}
}

// A junction named like a profile is not a real folder: neither it nor what it points to is touched,
// even when it looks old.
func TestSweepSkipsJunction(t *testing.T) {
	root, target := t.TempDir(), t.TempDir()
	keep := filepath.Join(target, "keep.txt")
	os.WriteFile(keep, []byte("x"), 0o644)
	link := filepath.Join(root, "whynet-browser-7")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("no junction here: %v %s", err, out)
	}
	sweepProfiles(root, time.Now().Add(24*time.Hour))
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("the junction's target lost its content: %v", err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the junction itself was touched: %v", err)
	}
}
