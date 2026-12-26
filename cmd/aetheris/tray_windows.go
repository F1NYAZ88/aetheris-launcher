package main

import (
	"unsafe"

	"aetheris-launcher/internal/app"
	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const trayMessage = 0x8000 + 42

var notifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
var setWndProc = user32.NewProc("SetWindowLongPtrW")
var callWndProc = user32.NewProc("CallWindowProcW")

// NOTIFYICONDATAW, including padding before handles on amd64.
type notifyData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	Title               [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         uintptr
}

var trayAvailable bool // UI thread only
var isIconic = user32.NewProc("IsIconic")

func showAndFocus(hwnd uintptr) {
	if iconic, _, _ := isIconic.Call(hwnd); iconic != 0 {
		showWindow.Call(hwnd, 9) // SW_RESTORE
	} else {
		showWindow.Call(hwnd, 5) // SW_SHOW (preserves maximized state)
	}
	foreground.Call(hwnd)
}

func hideToTray(hwnd uintptr) {
	if trayAvailable {
		showWindow.Call(hwnd, 0)
	} else {
		showWindow.Call(hwnd, 6)
	}
}

func trayMenu(w webview2.WebView, ctrl *app.App) {
	hwnd := uintptr(w.Window())
	menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(menu)
	for i, label := range []string{"Открыть Aetheris", "Играть", "Выход"} {
		user32.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(wide(label))))
	}
	var pt struct{ X, Y int32 }
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	foreground.Call(hwnd)
	cmd, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	user32.NewProc("PostMessageW").Call(hwnd, 0, 0, 0)
	switch cmd {
	case 1, 2:
		showAndFocus(hwnd)
		if cmd == 2 {
			ctrl.Emit("launcher:play", true)
		}
	case 3:
		w.Terminate()
	}
}

func installTray(w webview2.WebView, ctrl *app.App) func() {
	hwnd := uintptr(w.Window())
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	icon, _, _ := user32.NewProc("LoadIconW").Call(module, 1)
	if icon == 0 {
		icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	data := notifyData{Window: hwnd, ID: 1, Flags: 7, Callback: trayMessage, Icon: icon}
	data.Size = uint32(unsafe.Sizeof(data))
	tip, _ := windows.UTF16FromString("Aetheris")
	copy(data.Tip[:], tip)
	notify := func(action uintptr) bool {
		ok, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(&data)))
		return ok != 0
	}
	recreated, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	var prev uintptr
	const wndProc = ^uintptr(3) // GWLP_WNDPROC (-4)
	callback := windows.NewCallback(func(h, msg, wp, lp uintptr) uintptr {
		switch msg {
		case trayMessage:
			switch lp {
			case 0x202:
				showAndFocus(h) // WM_LBUTTONUP
			case 0x205:
				trayMenu(w, ctrl) // WM_RBUTTONUP
			}
			return 0
		case 0x10: // WM_CLOSE
			if ctrl.TrayMode() {
				hideToTray(h)
				return 0
			}
		case 0x02: // WM_DESTROY
			notify(2)
			trayAvailable = false
		case 0x06: // WM_ACTIVATE
			ctrl.Emit("launcher:windowActive", (wp&0xffff != 0) && (wp>>16 == 0))
		case recreated:
			if recreated != 0 {
				trayAvailable = notify(0)
			}
		}
		result, _, _ := callWndProc.Call(prev, h, msg, wp, lp)
		return result
	})
	prev, _, _ = setWndProc.Call(hwnd, wndProc, callback)
	if prev == 0 {
		return func() {}
	}
	trayAvailable = notify(0)
	return func() {
		if trayAvailable {
			notify(2)
		}
		trayAvailable = false
		setWndProc.Call(hwnd, wndProc, prev)
	}
}
