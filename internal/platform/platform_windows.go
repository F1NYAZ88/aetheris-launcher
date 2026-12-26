//go:build windows

package platform

import (
	"encoding/base64"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	user32                   = windows.NewLazySystemDLL("user32.dll")
	shell32                  = windows.NewLazySystemDLL("shell32.dll")
	ole32                    = windows.NewLazySystemDLL("ole32.dll")
	comdlg32                 = windows.NewLazySystemDLL("comdlg32.dll")
	crypt32                  = windows.NewLazySystemDLL("crypt32.dll")
	dwmapi                   = windows.NewLazySystemDLL("dwmapi.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procSHBrowseForFolderW   = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")
	procShellExecuteW        = shell32.NewProc("ShellExecuteW")
	procCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")
	procCoInitializeEx       = ole32.NewProc("CoInitializeEx")
	procGetOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	procCryptProtectData     = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData   = crypt32.NewProc("CryptUnprotectData")
	procDwmSetWindowAttr     = dwmapi.NewProc("DwmSetWindowAttribute")
	procShowWindow           = user32.NewProc("ShowWindow")
	procIsIconic             = user32.NewProc("IsIconic")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procIsWindowVisible      = user32.NewProc("IsWindowVisible")
	procMessageBoxW          = user32.NewProc("MessageBoxW")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type dataBlob struct {
	Size uint32
	Data *byte
}

type browseInfoW struct {
	HwndOwner      uintptr
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

type openFileNameW struct {
	LStructSize       uint32
	HwndOwner         uintptr
	HInstance         uintptr
	LpstrFilter       *uint16
	LpstrCustomFilter *uint16
	NMaxCustFilter    uint32
	NFilterIndex      uint32
	LpstrFile         *uint16
	NMaxFile          uint32
	LpstrFileTitle    *uint16
	NMaxFileTitle     uint32
	LpstrInitialDir   *uint16
	LpstrTitle        *uint16
	Flags             uint32
	NFileOffset       uint16
	NFileExtension    uint16
	LpstrDefExt       *uint16
	LCustData         uintptr
	LpfnHook          uintptr
	LpTemplateName    *uint16
	PvReserved        uintptr
	DwReserved        uint32
	FlagsEx           uint32
}

const dpapiPrefix = "dpapi:"

// SystemRAMMB returns total physical memory in megabytes.
func SystemRAMMB() int {
	ms := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 || ms.TotalPhys == 0 {
		return 8192
	}
	return int(ms.TotalPhys / (1024 * 1024))
}

// ProtectSecret encrypts sensitive tokens using Windows DPAPI.
func ProtectSecret(plain string) string {
	if plain == "" {
		return ""
	}
	inBytes := []byte(plain)
	inBlob := dataBlob{Size: uint32(len(inBytes)), Data: &inBytes[0]}
	var outBlob dataBlob
	const cryptProtectUIForbidden = 0x1
	r, _, _ := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 || outBlob.Data == nil {
		return ""
	}
	defer func() {
		_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	}()
	cipherBytes := unsafe.Slice(outBlob.Data, outBlob.Size)
	return dpapiPrefix + base64.StdEncoding.EncodeToString(cipherBytes)
}

// UnprotectSecret decrypts DPAPI-protected values cleanly.
func UnprotectSecret(stored string) string {
	if stored == "" {
		return ""
	}
	if strings.HasPrefix(stored, "enc:") {
		// Electron SafeStorage tokens cannot be decoded here; require fresh auth.
		return ""
	}
	if !strings.HasPrefix(stored, dpapiPrefix) {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, dpapiPrefix))
	if err != nil || len(raw) == 0 {
		return ""
	}
	inBlob := dataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var outBlob dataBlob
	const cryptProtectUIForbidden = 0x1
	r, _, _ := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 || outBlob.Data == nil {
		return ""
	}
	defer func() {
		_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	}()
	plainBytes := unsafe.Slice(outBlob.Data, outBlob.Size)
	return string(plainBytes)
}

// OpenPath opens a folder or file in Windows Explorer.
func OpenPath(target string) error {
	return openTarget(filepath.Clean(target))
}

func openTarget(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	filePtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(filePtr)), 0, 0, 1)
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW(%s): %v", target, callErr)
	}
	return nil
}

// OpenExternal opens an HTTP/HTTPS URL in the default browser.
func OpenExternal(rawURL string) error {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return fmt.Errorf("unsupported URL")
	}
	return openTarget(rawURL)
}

// SelectFolderDialog opens a native Windows folder selection dialog.
func SelectFolderDialog(ownerHWND uintptr, title string) string {
	_, _, _ = procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	titlePtr, _ := windows.UTF16PtrFromString(title)
	display := make([]uint16, windows.MAX_PATH)
	const (
		bifReturnOnlyFSDirs = 0x0001
		bifNewDialogStyle   = 0x0040
		bifEditBox          = 0x0010
	)
	bi := browseInfoW{
		HwndOwner:      ownerHWND,
		PszDisplayName: &display[0],
		LpszTitle:      titlePtr,
		UlFlags:        bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox,
	}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(pidl)
	buf := make([]uint16, windows.MAX_PATH)
	ok, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// SelectJavaDialog opens a native Windows file picker filtered to java.exe.
func SelectJavaDialog(ownerHWND uintptr) string {
	fileBuf := make([]uint16, 4096)
	filter := syscall.StringToUTF16("Java (java.exe)\x00java.exe;javaw.exe\x00All Files (*.*)\x00*.*\x00\x00")
	// Note: StringToUTF16 stops at first NUL unless built manually, so build filter slice carefully.
	_ = filter
	filterUTF16 := buildMultiStringFilter("Java Executable (java.exe)", "java.exe;javaw.exe", "All Files (*.*)", "*.*")
	titlePtr, _ := windows.UTF16PtrFromString("Выберите java.exe")
	const (
		ofnPathMustExist = 0x00000800
		ofnFileMustExist = 0x00001000
		ofnNoChangeDir   = 0x00000008
	)
	ofn := openFileNameW{
		LStructSize:  uint32(unsafe.Sizeof(openFileNameW{})),
		HwndOwner:    ownerHWND,
		LpstrFilter:  &filterUTF16[0],
		NFilterIndex: 1,
		LpstrFile:    &fileBuf[0],
		NMaxFile:     uint32(len(fileBuf)),
		LpstrTitle:   titlePtr,
		Flags:        ofnPathMustExist | ofnFileMustExist | ofnNoChangeDir,
	}
	ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(fileBuf)
}

func buildMultiStringFilter(pairs ...string) []uint16 {
	var out []uint16
	for _, p := range pairs {
		out = append(out, syscall.StringToUTF16(p)...)
	}
	out = append(out, 0)
	return out
}

// ApplyWindowTheme toggles Windows 10/11 immersive dark mode on the native window caption bar.
func ApplyWindowTheme(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}
	var val int32
	if dark {
		val = 1
	}
	const dwmwaUseImmersiveDarkMode = 20
	const dwmwaUseImmersiveDarkModePre20H1 = 19
	r, _, _ := procDwmSetWindowAttr.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
	if r != 0 {
		_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaUseImmersiveDarkModePre20H1, uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
	}
}

// SetWindowVisible shows or hides the native window.
func SetWindowVisible(hwnd uintptr, visible bool) {
	if hwnd == 0 {
		return
	}
	const (
		swHide    = 0
		swShow    = 5
		swRestore = 9
	)
	if visible {
		if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
			_, _, _ = procShowWindow.Call(hwnd, swRestore)
		} else {
			_, _, _ = procShowWindow.Call(hwnd, swShow)
		}
		_, _, _ = procSetForegroundWindow.Call(hwnd)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
}

// IsWindowVisible reports whether the Win32 window is currently visible.
func IsWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return true
	}
	r, _, _ := procIsWindowVisible.Call(hwnd)
	return r != 0
}

// ShowErrorBox displays a native Windows message box on fatal startup errors.
func ShowErrorBox(title, text string) {
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(text)
	const mbOKError = 0x10
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbOKError)
}

// HideProcessWindow sets SysProcAttr to prevent console window flashing when spawning java.exe.
func HideProcessWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// LocalWebViewDataDir returns the %LOCALAPPDATA%\aetheris-launcher\webview2 path.
func LocalWebViewDataDir() string {
	base := ""
	if v, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil {
		base = v
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "aetheris-launcher", "webview2")
}
