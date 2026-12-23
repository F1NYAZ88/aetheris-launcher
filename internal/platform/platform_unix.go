//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// SystemRAMMB parses /proc/meminfo on Linux or falls back to 8192 MB.
func SystemRAMMB() int {
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						if kb, err := strconv.Atoi(fields[1]); err == nil && kb > 0 {
							return kb / 1024
						}
					}
				}
			}
		}
	}
	return 8192
}

// ProtectSecret stores secrets as-is on non-Windows dev builds.
func ProtectSecret(plain string) string {
	return plain
}

// UnprotectSecret clears legacy Electron SafeStorage tokens or returns plain strings.
func UnprotectSecret(stored string) string {
	if strings.HasPrefix(stored, "enc:") {
		return ""
	}
	return stored
}

// OpenPath opens a folder with the OS default file manager.
func OpenPath(target string) error {
	return openTarget(filepath.Clean(target))
}

func openTarget(target string) error {
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	return exec.Command(bin, target).Start()
}

// OpenExternal opens an HTTP/HTTPS URL in the default browser.
func OpenExternal(rawURL string) error {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		return nil
	}
	return openTarget(rawURL)
}

// SelectFolderDialog opens zenity or kdialog folder picker on Linux.
func SelectFolderDialog(_ uintptr, title string) string {
	if zenity, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command(zenity, "--file-selection", "--directory", "--title="+title).Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
		return ""
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command(kdialog, "--getexistingdirectory", ".", "--title", title).Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// SelectJavaDialog opens zenity or kdialog file picker on Linux.
func SelectJavaDialog(_ uintptr) string {
	if zenity, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command(zenity, "--file-selection", "--title=Выберите исполняемый файл Java").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
		return ""
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command(kdialog, "--getopenfilename", "/usr/lib/jvm").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

// HideProcessWindow is a no-op on Unix platforms.
func HideProcessWindow(_ *exec.Cmd) {}

// ApplyWindowTheme is a no-op on Unix platforms.
func ApplyWindowTheme(_ uintptr, _ bool) {}

// SetWindowVisible is a no-op on Unix platforms.
func SetWindowVisible(_ uintptr, _ bool) {}

// IsWindowVisible always returns true on Unix platforms.
func IsWindowVisible(_ uintptr) bool { return true }
