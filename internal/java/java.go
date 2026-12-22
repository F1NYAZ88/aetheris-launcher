package java

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"aetheris-launcher/internal/platform"
)

// Installation describes a discovered Java runtime.
type Installation struct {
	Path    string `json:"path"`
	Major   int    `json:"major"`
	Label   string `json:"label"`
	Is64Bit bool   `json:"is64Bit"`
}

var versionQuoteRe = regexp.MustCompile(`version\s+"([^"]+)"`)

// ParseJavaMajorVersion extracts the Java major version number from `java -version` output.
func ParseJavaMajorVersion(versionOutput string) int {
	m := versionQuoteRe.FindStringSubmatch(versionOutput)
	if len(m) < 2 {
		return 0
	}
	raw := m[1]
	if strings.HasPrefix(raw, "1.") {
		parts := strings.Split(raw, ".")
		if len(parts) >= 2 {
			if maj, err := strconv.Atoi(parts[1]); err == nil && maj > 0 {
				return maj
			}
			return 8
		}
	}
	token := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '.' || r == '+' || r == '_' || r == '-'
	})
	if len(token) > 0 {
		if maj, err := strconv.Atoi(token[0]); err == nil {
			return maj
		}
	}
	return 0
}

// InspectJavaBinary invokes `<javaBin> -version` and parses version & architecture.
func InspectJavaBinary(javaBin string) *Installation {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, javaBin, "-version")
	platform.HideProcessWindow(cmd)
	outBytes, err := cmd.CombinedOutput()
	if err != nil && len(outBytes) == 0 {
		return nil
	}
	output := strings.TrimSpace(string(outBytes))
	major := ParseJavaMajorVersion(output)
	if major == 0 {
		return nil
	}
	lines := strings.Split(output, "\n")
	versionLine := strings.TrimSpace(lines[0])
	lower := strings.ToLower(output)
	is64 := strings.Contains(lower, "64-bit") || strings.Contains(lower, "aarch64") || strings.Contains(lower, "amd64") || strings.Contains(lower, "x86_64")
	return &Installation{
		Path:    javaBin,
		Major:   major,
		Label:   versionLine,
		Is64Bit: is64,
	}
}

func collectCandidateJavaPaths() []string {
	seen := make(map[string]bool)
	var list []string
	add := func(p string) {
		if p == "" {
			return
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if !seen[p] {
				seen[p] = true
				list = append(list, p)
			}
		}
	}

	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}

	if javaHome := os.Getenv("JAVA_HOME"); javaHome != "" {
		add(filepath.Join(javaHome, "bin", exeName))
	}

	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir != "" {
			add(filepath.Join(dir, exeName))
		}
	}

	switch runtime.GOOS {
	case "linux":
		for _, root := range []string{"/usr/lib/jvm", "/usr/java", "/opt/java", "/opt/jdk"} {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range entries {
				add(filepath.Join(root, e.Name(), "bin", "java"))
			}
		}
	case "darwin":
		const macRoot = "/Library/Java/JavaVirtualMachines"
		if entries, err := os.ReadDir(macRoot); err == nil {
			for _, e := range entries {
				add(filepath.Join(macRoot, e.Name(), "Contents", "Home", "bin", "java"))
			}
		}
	case "windows":
		var bases []string
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if v := os.Getenv(env); v != "" {
				bases = append(bases, v)
			}
		}
		if len(bases) == 0 {
			bases = append(bases, `C:\Program Files`, `C:\Program Files (x86)`)
		}
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			bases = append(bases, filepath.Join(localApp, "Programs"))
		}
		vendors := []string{"Java", "Eclipse Adoptium", "AdoptOpenJDK", "Microsoft", "Zulu", "BellSoft", "Amazon Corretto", "Semeru"}
		for _, base := range bases {
			for _, vendor := range vendors {
				root := filepath.Join(base, vendor)
				entries, err := os.ReadDir(root)
				if err != nil {
					continue
				}
				for _, e := range entries {
					add(filepath.Join(root, e.Name(), "bin", "java.exe"))
				}
			}
		}
	}

	return list
}

// DetectJavaInstallations probes all candidate Java paths concurrently.
func DetectJavaInstallations() []Installation {
	candidates := collectCandidateJavaPaths()
	results := make([]*Installation, len(candidates))
	var wg sync.WaitGroup
	for i, c := range candidates {
		wg.Add(1)
		go func(idx int, bin string) {
			defer wg.Done()
			results[idx] = InspectJavaBinary(bin)
		}(i, c)
	}
	wg.Wait()

	seen := make(map[string]bool)
	var out []Installation
	for _, r := range results {
		if r == nil || seen[r.Path] {
			continue
		}
		seen[r.Path] = true
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Major > out[j].Major
	})
	return out
}

// ResolveJavaForVersion picks the configured Java path or auto-selects a compatible runtime.
func ResolveJavaForVersion(configuredPath string, requiredMajor int) (*Installation, error) {
	if requiredMajor <= 0 {
		requiredMajor = 17
	}
	trimmed := strings.TrimSpace(configuredPath)
	if trimmed != "" {
		info := InspectJavaBinary(trimmed)
		if info == nil {
			return nil, fmt.Errorf("указанный путь к Java не работает: %s", configuredPath)
		}
		if info.Major < requiredMajor {
			return nil, fmt.Errorf("выбранная Java %d устарела для этой версии Minecraft (требуется Java %d+)", info.Major, requiredMajor)
		}
		return info, nil
	}

	detected := DetectJavaInstallations()
	installHint := fmt.Sprintf("Установите OpenJDK %d (например, jre%d-openjdk) или укажите путь к java вручную в настройках.", requiredMajor, requiredMajor)
	if runtime.GOOS == "windows" {
		installHint = fmt.Sprintf("Скачайте Eclipse Temurin Java %d (adoptium.net) или укажите путь к java.exe вручную в настройках.", requiredMajor)
	}

	if len(detected) == 0 {
		return nil, fmt.Errorf("Java не найдена на компьютере. %s", installHint)
	}

	for _, j := range detected {
		if j.Major == requiredMajor && j.Is64Bit {
			return &j, nil
		}
	}
	for _, j := range detected {
		if j.Major == requiredMajor {
			return &j, nil
		}
	}
	for _, j := range detected {
		if j.Major >= requiredMajor && j.Is64Bit {
			return &j, nil
		}
	}
	for _, j := range detected {
		if j.Major >= requiredMajor {
			return &j, nil
		}
	}

	return nil, fmt.Errorf("для этой версии Minecraft требуется Java %d+, а на компьютере найдена только Java %d. %s", requiredMajor, detected[0].Major, installHint)
}
