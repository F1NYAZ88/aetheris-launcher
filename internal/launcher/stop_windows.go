package launcher

import (
	"golang.org/x/sys/windows"
	"os"
	"unsafe"
)

var postMessage = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
var closeGameWindows = windows.NewCallback(func(hwnd windows.HWND, target *uint32) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err == nil && pid == *target {
		postMessage.Call(uintptr(hwnd), 0x10, 0, 0) // WM_CLOSE
	}
	return 1
})

func requestStop(p *os.Process) {
	pid := uint32(p.Pid)
	_ = windows.EnumWindows(closeGameWindows, unsafe.Pointer(&pid))
}
