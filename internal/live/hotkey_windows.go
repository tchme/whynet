package live

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	registerHotkey       = user32.NewProc("RegisterHotKey")
	unregisterHotkey     = user32.NewProc("UnregisterHotKey")
	peekMessage          = user32.NewProc("PeekMessageW")
)

const (
	vkControl  = 0x11
	vkMenu     = 0x12 // Alt
	hotkeyPoll = 30 * time.Millisecond
)

// Hotkey watches Ctrl+Alt+L during a single recording.
type Hotkey struct {
	stop, done chan struct{}
}

// ListenHotkey calls onPress on every press of Ctrl+Alt+L until Close. Polling cannot be
// refused, unlike a registered hotkey another program holds.
func ListenHotkey(onPress func()) *Hotkey {
	return listenHotkey(onPress, false)
}

// ListenAppHotkey also catches taps shorter than the poll interval. Keep the
// game mode polling-only: games using RIDEV_NOHOTKEYS can suppress WM_HOTKEY.
func ListenAppHotkey(onPress func()) *Hotkey {
	return listenHotkey(onPress, true)
}

func listenHotkey(onPress func(), register bool) *Hotkey {
	h := &Hotkey{stop: make(chan struct{}), done: make(chan struct{})}
	ready := make(chan struct{})
	go func() {
		defer close(h.done)
		registered := false
		if register {
			// A thread-owned hotkey must be read and released on the same thread.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			const mod = 0x4000 | 0x0002 | 0x0001 // MOD_NOREPEAT, CONTROL, ALT
			if ok, _, _ := registerHotkey.Call(0, 1, mod, 'L'); ok != 0 {
				registered = true
				defer unregisterHotkey.Call(0, 1)
			}
		}
		close(ready)
		t := time.NewTicker(hotkeyPoll)
		defer t.Stop()
		was := false
		for {
			select {
			case <-h.stop:
				return
			case <-t.C:
			}
			down := keyDown(vkControl) && keyDown(vkMenu) && keyDown('L')
			tap := registered && hotkeyMessage()
			if tap || down && !was { // the app recorder coalesces overlapping notifications
				func() {
					defer func() { recover() }()
					onPress()
				}()
			}
			was = down
		}
	}()
	<-ready
	return h
}

func hotkeyMessage() bool {
	const wmHotkey = 0x0312
	var msg struct {
		window              uintptr
		message             uint32
		wparam, lparam      uintptr
		time, x, y, private uint32
	}
	// HWND(-1) restricts the read to thread messages. PM_REMOVE consumes the event.
	ok, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&msg)), ^uintptr(0), wmHotkey, wmHotkey, 1)
	return ok != 0 && msg.message == wmHotkey && msg.wparam == 1
}

func keyDown(vk uintptr) bool {
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return r&0x8000 != 0
}

// Close stops watching.
func (h *Hotkey) Close() {
	if h == nil {
		return
	}
	close(h.stop)
	<-h.done
}
