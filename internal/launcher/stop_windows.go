package launcher

import (
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/windows"
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	postMessage         = user32.NewProc("PostMessageW")
	isWindowVisibleProc = user32.NewProc("IsWindowVisible")
	enumWindowsProc     = user32.NewProc("EnumWindows")

	stopMu       sync.Mutex
	stopSent     int
	stopFallback []uintptr
)

var closeGameWindows = windows.NewCallback(func(hwnd windows.HWND, targetPID uintptr) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err == nil && uintptr(pid) == targetPID {
		if vis, _, _ := isWindowVisibleProc.Call(uintptr(hwnd)); vis != 0 {
			postMessage.Call(uintptr(hwnd), 0x10, 0, 0) // WM_CLOSE
			stopSent++
		} else {
			stopFallback = append(stopFallback, uintptr(hwnd))
		}
	}
	return 1
})

func requestStop(p *os.Process) {
	if p == nil {
		return
	}
	stopMu.Lock()
	defer stopMu.Unlock()
	stopSent = 0
	stopFallback = nil
	enumWindowsProc.Call(closeGameWindows, uintptr(uint32(p.Pid)))
	if stopSent == 0 {
		for _, hwnd := range stopFallback {
			postMessage.Call(hwnd, 0x10, 0, 0)
		}
	}
}

func detachProcess(_ *exec.Cmd) {}
