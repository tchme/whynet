package main

import (
	"context"
	"runtime"
	"sync"
	"time"
	"unsafe"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

// One message-only window per background recording. Never hide the main
// window until Shell_NotifyIcon has accepted its way back.
const trayMessage = 0x8000 + 73

var (
	trayModule    = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	trayNotify    = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayRegister  = user32.NewProc("RegisterClassExW")
	trayCreate    = user32.NewProc("CreateWindowExW")
	trayDestroy   = user32.NewProc("DestroyWindow")
	trayDefault   = user32.NewProc("DefWindowProcW")
	trayPeek      = user32.NewProc("PeekMessageW")
	trayDispatch  = user32.NewProc("DispatchMessageW")
	trayClassIcon = user32.NewProc("GetClassLongPtrW")
	trayLoadIcon  = user32.NewProc("LoadIconW")
	trayCallbacks sync.Map
	trayClass     = sync.OnceValue(registerTray)
)

type trayIcon struct {
	size               uint32
	window             uintptr
	id, flags, message uint32
	icon               uintptr
	tip                [128]uint16
	state, mask        uint32
	info               [256]uint16
	version            uint32
	title              [64]uint16
	infoFlags          uint32
	guid               windows.GUID
	balloon            uintptr
}

func trayProc(hwnd, msg, w, l uintptr) uintptr {
	if msg == trayMessage {
		switch l & 0xffff {
		case 0x202, 0x205, 0x400, 0x401: // mouse button up, NIN_SELECT, NIN_KEYSELECT
			if ch, ok := trayCallbacks.Load(hwnd); ok {
				select {
				case ch.(chan struct{}) <- struct{}{}:
				default:
				}
			}
		}
		return 0
	}
	v, _, _ := trayDefault.Call(hwnd, msg, w, l)
	return v
}

func registerTray() uintptr {
	name, _ := windows.UTF16PtrFromString("WhyNetRecordingTray")
	c := struct {
		size, style                        uint32
		proc                               uintptr
		classExtra, windowExtra            int32
		instance, icon, cursor, background uintptr
		menu, name                         *uint16
		small                              uintptr
	}{proc: windows.NewCallback(trayProc), name: name}
	c.instance, _, _ = trayModule.Call(0)
	c.size = uint32(unsafe.Sizeof(c))
	atom, _, _ := trayRegister.Call(uintptr(unsafe.Pointer(&c)))
	return atom
}

func trayLoop(ctx context.Context, tip string, ready chan<- bool, clicked chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer func() { recover() }()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class := trayClass()
	if class == 0 {
		return
	}
	instance, _, _ := trayModule.Call(0)
	hwnd, _, _ := trayCreate.Call(0, class, 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, instance, 0) // HWND_MESSAGE
	if hwnd == 0 {
		return
	}
	defer trayDestroy.Call(hwnd)
	trayCallbacks.Store(hwnd, clicked)
	defer trayCallbacks.Delete(hwnd)
	icon, _, _ := trayClassIcon.Call(ownWindow(), ^uintptr(13)) // GCLP_HICON
	if icon == 0 {
		icon, _, _ = trayLoadIcon.Call(0, 32512)
	}
	n := trayIcon{window: hwnd, id: 1, flags: 7, message: trayMessage, icon: icon}
	n.size = uint32(unsafe.Sizeof(n))
	text, _ := windows.UTF16FromString(tip)
	copy(n.tip[:len(n.tip)-1], text)
	notify := func(action uintptr) bool {
		ok, _, _ := trayNotify.Call(action, uintptr(unsafe.Pointer(&n)))
		return ok != 0
	}
	if !notify(0) {
		return
	}
	defer notify(2)
	ready <- true
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	pulse := time.NewTicker(5 * time.Second)
	defer pulse.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pulse.C:
			// Explorer can restart. Restore the main window if the icon is gone.
			if !notify(1) {
				return
			}
		case <-tick.C:
			var msg struct {
				window              uintptr
				message             uint32
				wparam, lparam      uintptr
				time, x, y, private uint32
			}
			for range 32 {
				ok, _, _ := trayPeek.Call(uintptr(unsafe.Pointer(&msg)), hwnd, 0, 0, 1)
				if ok == 0 {
					break
				}
				trayDispatch.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}
	}
}

// A click restores the window without ending the recording. The mark and
// cancel buttons remain available even if Explorer cannot create the icon.
func (a *App) recordInTray(tip string) func() {
	ctx, cancel := context.WithCancel(a.ctx)
	ready := make(chan bool, 1)
	clicked, done := make(chan struct{}, 1), make(chan struct{})
	go trayLoop(ctx, tip, ready, clicked, done)
	select {
	case <-ready:
	case <-done:
		cancel()
		return func() {}
	case <-ctx.Done():
		cancel()
		return func() {}
	case <-time.After(1500 * time.Millisecond):
		cancel()
		return func() {}
	}
	wails.WindowHide(a.ctx)
	shown := make(chan struct{})
	go func() {
		defer close(shown)
		select {
		case <-clicked:
		case <-done:
		case <-ctx.Done():
		}
		cancel()
		if a.ctx.Err() == nil {
			wails.WindowShow(a.ctx)
			wails.WindowUnminimise(a.ctx)
		}
	}()
	return func() {
		cancel()
		select {
		case <-shown:
		case <-time.After(time.Second):
		}
	}
}
