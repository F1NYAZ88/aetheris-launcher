package main

import (
	"golang.org/x/sys/windows"
	"time"
	"unsafe"
)

var user32 = windows.NewLazySystemDLL("user32.dll")
var showWindow = user32.NewProc("ShowWindow")
var foreground = user32.NewProc("SetForegroundWindow")

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func singleInstance(_ func()) (func(), error) {
	h, err := windows.CreateMutex(nil, false, wide(`Local\AetherisLauncherSingleInstance`))
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(h)
		find := user32.NewProc("FindWindowW")
		for range 60 {
			hwnd, _, _ := find.Call(uintptr(unsafe.Pointer(wide("webview"))), uintptr(unsafe.Pointer(wide("Aetheris"))))
			if hwnd != 0 {
				showWindow.Call(hwnd, 9)
				foreground.Call(hwnd)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}
