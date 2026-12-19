package main

import (
	"testing"
	"unsafe"
)

func TestTrayNotification(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(trayIcon{}) != 976 {
		t.Fatalf("NOTIFYICONDATAW size %d", unsafe.Sizeof(trayIcon{}))
	}
	ch := make(chan struct{}, 1)
	const hwnd = uintptr(12345)
	trayCallbacks.Store(hwnd, ch)
	defer trayCallbacks.Delete(hwnd)
	trayProc(hwnd, trayMessage, 1, 0x200)
	if len(ch) != 0 {
		t.Fatal("motion reopened window")
	}
	trayProc(hwnd, trayMessage, 1, 0x202)
	trayProc(hwnd, trayMessage, 1, 0x205)
	if len(ch) != 1 {
		t.Fatal("no restore request")
	}
}
