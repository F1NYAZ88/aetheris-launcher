package platform

import (
	"os"
	"path/filepath"
	"runtime"
)

// ConfigDir returns the per-user configuration directory matching Electron's userData path.
func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "aetheris-launcher"), nil
}

// MojangOSName maps runtime.GOOS to Mojang library rule OS names.
func MojangOSName() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "osx"
	default:
		return "linux"
	}
}

// MojangArchNames maps runtime.GOARCH to Mojang library rule architecture aliases.
func MojangArchNames() []string {
	switch runtime.GOARCH {
	case "amd64":
		return []string{"x86_64", "x64", "amd64"}
	case "arm64":
		return []string{"arm64", "aarch64"}
	case "386":
		return []string{"x86"}
	default:
		return []string{runtime.GOARCH}
	}
}

// ArchBits returns "32" or "64" for legacy Mojang native classifier templates.
func ArchBits() string {
	if runtime.GOARCH == "386" {
		return "32"
	}
	return "64"
}
