package probe

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"whynet/internal/etw"
)

// browsers in order of preference, all Chromium (the same switches and DevTools protocol): Edge,
// then Chrome, then plain Chromium builds for a PC with Edge removed (a friend's Windows 10 had neither).
// Not usable (2026-11-16): Yandex Browser refuses remote debugging ("disallowed by the system admin"),
// Opera GX opens the port but aborts the navigation (ERR_ABORTED).
// shortcut: Brave and Vivaldi were not run live (none on the author's PC); confirm on the first report that has them.
var browsers = []struct{ exe, dir string }{
	{"msedge.exe", `Microsoft\Edge\Application`},
	{"chrome.exe", `Google\Chrome\Application`},
	{"brave.exe", `BraveSoftware\Brave-Browser\Application`},
	{"vivaldi.exe", `Vivaldi\Application`},
}

// findBrowser returns the first browser of the list installed here (Windows 10 and 11 alike), or "".
func findBrowser() string {
	var candidates []string
	for _, b := range browsers {
		for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			if k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+b.exe, registry.QUERY_VALUE); err == nil {
				if p, _, err := k.GetStringValue(""); err == nil {
					candidates = append(candidates, strings.Trim(p, `"`)) // some installers quote the path
				}
				k.Close()
			}
		}
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if base := os.Getenv(env); base != "" {
				candidates = append(candidates, filepath.Join(base, b.dir, b.exe))
			}
		}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procGetWindowT  = user32.NewProc("GetWindowTextW")
	procPostMessage = user32.NewProc("PostMessageW")
)

// One callback for the whole program: Go can create only ~2000 and never frees them.
var (
	enumMu  sync.Mutex
	enumPID uint32
	enumOut []windows.HWND
	enumCB  = windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var owner uint32
		windows.GetWindowThreadProcessId(h, &owner)
		if (enumPID == 0 || owner == enumPID) && windows.IsWindowVisible(h) { // 0: every process
			enumOut = append(enumOut, h)
		}
		return 1 // keep going
	})
)

// browserWindows lists the visible top-level windows of a process (0: of every process).
func browserWindows(pid uint32) []windows.HWND {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumPID, enumOut = pid, nil
	windows.EnumWindows(enumCB, nil)
	return enumOut
}

// Wait may finish while select serves a timer, Done or cancellation. WithHandle
// pins the original process for the visit and skips it entirely after Wait.
func withBrowserWindows(p *os.Process, visit func(windows.HWND) bool) {
	_ = p.WithHandle(func(h uintptr) {
		handle := windows.Handle(h)
		pid, err := windows.GetProcessId(handle)
		if err != nil {
			return
		}
		alive := func() bool {
			state, err := windows.WaitForSingleObject(handle, 0)
			return err == nil && state == uint32(windows.WAIT_TIMEOUT)
		}
		visitLauncherWindows(pid, alive, browserWindows, windows.GetWindowThreadProcessId, visit)
	})
}

// A window can change owners between enumeration and use. Stop on process
// exit or when visit returns true. Never pass the all-processes sentinel.
func visitLauncherWindows(pid uint32, alive func() bool, list func(uint32) []windows.HWND,
	owner func(windows.HWND, *uint32) (uint32, error), visit func(windows.HWND) bool) {
	if pid == 0 || !alive() {
		return
	}
	for _, h := range list(pid) {
		if !alive() {
			return
		}
		var current uint32
		thread, err := owner(h, &current)
		if err == nil && thread != 0 && current == pid && visit(h) {
			return
		}
	}
}

// windowTitle is the title of the process's first visible window (a browser puts the page title there).
func windowTitle(p *os.Process) string {
	var title string
	var buf [512]uint16
	withBrowserWindows(p, func(h windows.HWND) bool {
		n, _, _ := procGetWindowT.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			title = windows.UTF16ToString(buf[:n])
		}
		return n > 0
	})
	return title
}

// closeWindows asks the process's windows to close, as the close button does.
func closeWindows(p *os.Process) {
	const wmClose = 0x0010
	withBrowserWindows(p, func(h windows.HWND) bool {
		procPostMessage.Call(uintptr(h), wmClose, 0, 0)
		return false
	})
}

// hideWindow keeps the browser from flashing a console or window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// dieWithUs ties the running browser to whynet: the job's last handle closes when whynet ends, even by
// a crash or a kill, and Windows then ends the browser; its helper processes follow it by themselves.
// What the person starts from the visible window stays outside the job (silent breakaway).
// On an error the check goes on without the job: release then does nothing.
// shortcut: whynet run as administrator: Edge may restart itself without the rights, outside the job;
// look for it by its profile folder if a run as administrator ever leaves one.
func dieWithUs(p *os.Process) (release func()) {
	job, err := windows.CreateJobObject(nil, nil) // not inheritable: a child would keep the job alive
	if err != nil {
		return func() {}
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return func() {}
	}
	assigned := false
	if err := p.WithHandle(func(h uintptr) {
		assigned = windows.AssignProcessToJobObject(job, windows.Handle(h)) == nil
	}); err != nil || !assigned {
		windows.CloseHandle(job)
		return func() {}
	}
	return sync.OnceFunc(func() { windows.CloseHandle(job) })
}

// profileName is what os.MkdirTemp("", "whynet-browser-*") makes.
var profileName = regexp.MustCompile(`^whynet-browser-\d+$`)

// SweepProfiles removes browser profile folders an earlier run left behind (a killed whynet cannot
// remove its own). Safe to call from a goroutine; never panics.
// shortcut: not when whynet runs as administrator: an administrator must not delete recursively in a
// folder an unprivileged process can swap; look the folders up by hand if they pile up there.
func SweepProfiles() {
	defer func() { _ = recover() }()
	if etw.Elevated() {
		return
	}
	sweepProfiles(os.TempDir(), time.Now())
}

// sweepProfiles deletes the folders of root that are certainly nobody's: a real directory (not a link
// or a junction) named like ours, untouched for twice the longest check, and renameable (Windows
// refuses to rename a folder while any process has a file open in it). Anything else stays, silently.
// Deleting happens under the new name, so a half-deleted folder still matches next time.
func sweepProfiles(root string, now time.Time) {
	entries, err := os.ReadDir(root) // not Glob: the temp path may contain brackets
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !profileName.MatchString(e.Name()) {
			continue
		}
		if info, err := e.Info(); err != nil || now.Sub(info.ModTime()) <= 2*maxVisible {
			continue
		}
		old := filepath.Join(root, e.Name())
		if os.Rename(old, old+"0") == nil {
			os.RemoveAll(old + "0")
		}
	}
}

// DefaultBrowserFamily is "firefox" when Firefox opens web links on this PC, else "chromium".
func DefaultBrowserFamily() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\https\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return "chromium"
	}
	defer k.Close()
	if id, _, _ := k.GetStringValue("ProgId"); strings.Contains(strings.ToLower(id), "firefox") {
		return "firefox"
	}
	return "chromium"
}
