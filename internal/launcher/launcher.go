package launcher

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aetheris-launcher/internal/auth"
	"aetheris-launcher/internal/buildinfo"
	"aetheris-launcher/internal/downloader"
	"aetheris-launcher/internal/java"
	"aetheris-launcher/internal/modpack"
	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/serverping"
	"aetheris-launcher/internal/store"
	"aetheris-launcher/internal/versions"
)

// Rule represents one Mojang allow/disallow rule on a library or argument.
type Rule struct {
	Action string `json:"action"`
	OS     *struct {
		Name string `json:"name"`
		Arch string `json:"arch"`
	} `json:"os,omitempty"`
	Features map[string]bool `json:"features,omitempty"`
}

// ArtifactInfo holds Mojang download metadata for a library or client jar.
type ArtifactInfo struct {
	Path string `json:"path,omitempty"`
	URL  string `json:"url"`
	SHA1 string `json:"sha1,omitempty"`
}

// Library represents a Maven/Mojang library entry in version JSON.
type Library struct {
	Name      string            `json:"name"`
	URL       string            `json:"url,omitempty"`
	Rules     []Rule            `json:"rules,omitempty"`
	Natives   map[string]string `json:"natives,omitempty"`
	Downloads *struct {
		Artifact    *ArtifactInfo           `json:"artifact,omitempty"`
		Classifiers map[string]ArtifactInfo `json:"classifiers,omitempty"`
	} `json:"downloads,omitempty"`
}

// ArgumentsSection contains Mojang game and JVM launch arguments.
type ArgumentsSection struct {
	Game []json.RawMessage `json:"game,omitempty"`
	JVM  []json.RawMessage `json:"jvm,omitempty"`
}

// VersionProfile mirrors a resolved Vanilla + Fabric version JSON.
type VersionProfile struct {
	ID                 string            `json:"id"`
	Type               string            `json:"type"`
	InheritsFrom       string            `json:"inheritsFrom,omitempty"`
	Jar                string            `json:"jar,omitempty"`
	MainClass          string            `json:"mainClass"`
	Assets             string            `json:"assets,omitempty"`
	MinecraftArguments string            `json:"minecraftArguments,omitempty"`
	Libraries          []Library         `json:"libraries"`
	Arguments          *ArgumentsSection `json:"arguments,omitempty"`
	AssetIndex         *struct {
		ID   string `json:"id"`
		URL  string `json:"url"`
		SHA1 string `json:"sha1"`
	} `json:"assetIndex,omitempty"`
	Downloads *struct {
		Client *ArtifactInfo `json:"client,omitempty"`
	} `json:"downloads,omitempty"`
	JavaVersion *struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion,omitempty"`
}

// RunningGame wraps the active Minecraft child process.
type RunningGame struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	done chan struct{}
}

// Stop lets Minecraft save the world. A timeout never starts a second JVM.
func (r *RunningGame) Stop(ctx context.Context) error {
	requestStop(r.cmd.Process)
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("Minecraft ещё не завершился. Закройте игру и повторите запуск")
	}
}

// Kill terminates the running Minecraft process immediately.
func (r *RunningGame) Kill() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil && r.cmd.Process != nil {
		return r.cmd.Process.Kill()
	}
	return nil
}

// IsRuleAllowed evaluates Mojang library/argument rule lists for current OS, arch, and features.
func IsRuleAllowed(rules []Rule, features map[string]bool) bool {
	if len(rules) == 0 {
		return true
	}
	currentOS := platform.MojangOSName()
	currentArches := platform.MojangArchNames()
	allowed := false

	for _, rule := range rules {
		matches := true
		if rule.OS != nil {
			if rule.OS.Name != "" && rule.OS.Name != currentOS {
				matches = false
			}
			if rule.OS.Arch != "" {
				foundArch := false
				for _, a := range currentArches {
					if a == rule.OS.Arch {
						foundArch = true
						break
					}
				}
				if !foundArch {
					matches = false
				}
			}
		}
		if len(rule.Features) > 0 {
			for featKey, featExpected := range rule.Features {
				if features[featKey] != featExpected {
					matches = false
					break
				}
			}
		}
		if matches {
			allowed = rule.Action == "allow"
		}
	}
	return allowed
}

// MavenCoordinateToRelPath translates group:artifact:version[:classifier][@ext] to a repository path.
func MavenCoordinateToRelPath(coord string) string {
	mainPart := coord
	ext := "jar"
	if atIdx := strings.IndexByte(coord, '@'); atIdx >= 0 {
		mainPart = coord[:atIdx]
		if extPart := coord[atIdx+1:]; extPart != "" {
			ext = extPart
		}
	}
	parts := strings.Split(mainPart, ":")
	var group, artifact, version, classifier string
	if len(parts) > 0 {
		group = parts[0]
	}
	if len(parts) > 1 {
		artifact = parts[1]
	}
	if len(parts) > 2 {
		version = parts[2]
	}
	if len(parts) > 3 {
		classifier = parts[3]
	}
	groupPath := strings.ReplaceAll(group, ".", "/")
	fileName := fmt.Sprintf("%s-%s.%s", artifact, version, ext)
	if classifier != "" {
		fileName = fmt.Sprintf("%s-%s-%s.%s", artifact, version, classifier, ext)
	}
	return fmt.Sprintf("%s/%s/%s/%s", groupPath, artifact, version, fileName)
}

func libraryKey(lib Library) string {
	if lib.Name == "" {
		b, _ := json.Marshal(lib)
		return string(b)
	}
	mainPart := strings.SplitN(lib.Name, "@", 2)[0]
	parts := strings.Split(mainPart, ":")
	var group, artifact, classifier string
	if len(parts) > 0 {
		group = parts[0]
	}
	if len(parts) > 1 {
		artifact = parts[1]
	}
	if len(parts) > 3 {
		classifier = parts[3]
	}
	return group + ":" + artifact + ":" + classifier
}

// ResolveVersionProfile loads versionId and recursively merges inheritsFrom parent profiles.
func ResolveVersionProfile(ctx context.Context, gameDir, versionID string, visited map[string]bool) (*VersionProfile, error) {
	if visited == nil {
		visited = make(map[string]bool)
	}
	if visited[versionID] {
		return nil, fmt.Errorf("обнаружена циклическая ссылка inheritsFrom для версии %s", versionID)
	}
	visited[versionID] = true

	jsonPath := filepath.Join(gameDir, "versions", versionID, versionID+".json")
	var raw []byte
	var err error
	if _, stErr := os.Stat(jsonPath); os.IsNotExist(stErr) {
		raw, err = versions.EnsureVanillaVersionJson(ctx, gameDir, versionID)
	} else {
		raw, err = os.ReadFile(jsonPath)
	}
	if err != nil {
		return nil, err
	}

	var current VersionProfile
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil, err
	}
	if current.InheritsFrom == "" {
		return &current, nil
	}

	parent, err := ResolveVersionProfile(ctx, gameDir, current.InheritsFrom, visited)
	if err != nil {
		return nil, err
	}

	seenKeys := make(map[string]bool)
	mergedLibs := make([]Library, 0, len(current.Libraries)+len(parent.Libraries))
	for _, lib := range current.Libraries {
		k := libraryKey(lib)
		seenKeys[k] = true
		mergedLibs = append(mergedLibs, lib)
	}
	for _, lib := range parent.Libraries {
		k := libraryKey(lib)
		if !seenKeys[k] {
			mergedLibs = append(mergedLibs, lib)
		}
	}

	var mergedArgs *ArgumentsSection
	if parent.Arguments != nil || current.Arguments != nil {
		mergedArgs = &ArgumentsSection{}
		if parent.Arguments != nil {
			mergedArgs.Game = append(mergedArgs.Game, parent.Arguments.Game...)
			mergedArgs.JVM = append(mergedArgs.JVM, parent.Arguments.JVM...)
		}
		if current.Arguments != nil {
			mergedArgs.Game = append(mergedArgs.Game, current.Arguments.Game...)
			mergedArgs.JVM = append(mergedArgs.JVM, current.Arguments.JVM...)
		}
	}

	out := *parent
	if current.ID != "" {
		out.ID = current.ID
	}
	if current.Type != "" {
		out.Type = current.Type
	}
	if current.MainClass != "" {
		out.MainClass = current.MainClass
	}
	out.Jar = current.Jar
	if out.Jar == "" {
		out.Jar = parent.Jar
	}
	if out.Jar == "" {
		out.Jar = parent.ID
	}
	if current.Downloads != nil {
		out.Downloads = current.Downloads
	}
	if current.AssetIndex != nil {
		out.AssetIndex = current.AssetIndex
	}
	if current.Assets != "" {
		out.Assets = current.Assets
	}
	if current.JavaVersion != nil {
		out.JavaVersion = current.JavaVersion
	}
	if current.MinecraftArguments != "" {
		out.MinecraftArguments = current.MinecraftArguments
	}
	out.Libraries = mergedLibs
	out.Arguments = mergedArgs
	out.InheritsFrom = ""
	return &out, nil
}

func collectLibraryDownloads(gameDir string, libraries []Library, features map[string]bool) (downloads []downloader.DownloadTask, classpathEntries []string, nativeJars []string) {
	osName := platform.MojangOSName()
	archBits := platform.ArchBits()
	seenURLPaths := make(map[string]bool)
	seenCP := make(map[string]bool)

	for _, lib := range libraries {
		if !IsRuleAllowed(lib.Rules, features) {
			continue
		}

		var artifactRel, artifactURL, artifactSHA1 string
		if lib.Downloads != nil && lib.Downloads.Artifact != nil {
			artifactRel = lib.Downloads.Artifact.Path
			artifactURL = lib.Downloads.Artifact.URL
			artifactSHA1 = lib.Downloads.Artifact.SHA1
		}
		if lib.Downloads == nil && lib.Name != "" {
			artifactRel = MavenCoordinateToRelPath(lib.Name)
			base := lib.URL
			if base == "" {
				base = "https://libraries.minecraft.net/"
			}
			if !strings.HasSuffix(base, "/") {
				base += "/"
			}
			artifactURL = base + artifactRel
		}

		if artifactRel != "" {
			destPath := filepath.Join(gameDir, "libraries", filepath.FromSlash(artifactRel))
			if artifactURL != "" && !seenURLPaths[destPath] {
				seenURLPaths[destPath] = true
				downloads = append(downloads, downloader.DownloadTask{
					URL:      artifactURL,
					DestPath: destPath,
					SHA1:     artifactSHA1,
					Label:    filepath.Base(destPath),
				})
			}
			if !seenCP[destPath] {
				seenCP[destPath] = true
				classpathEntries = append(classpathEntries, destPath)
			}
			if strings.Contains(lib.Name, ":natives-"+osName) || (osName == "osx" && strings.Contains(lib.Name, ":natives-macos")) {
				nativeJars = append(nativeJars, destPath)
			}
		}

		if tmpl, ok := lib.Natives[osName]; ok && tmpl != "" && lib.Downloads != nil && lib.Downloads.Classifiers != nil {
			classifierKey := strings.ReplaceAll(tmpl, "${arch}", archBits)
			if nativeInfo, exists := lib.Downloads.Classifiers[classifierKey]; exists {
				nativeRel := nativeInfo.Path
				if nativeRel == "" {
					nativeRel = MavenCoordinateToRelPath(lib.Name + ":" + classifierKey)
				}
				nativeDest := filepath.Join(gameDir, "libraries", filepath.FromSlash(nativeRel))
				if nativeInfo.URL != "" && !seenURLPaths[nativeDest] {
					seenURLPaths[nativeDest] = true
					downloads = append(downloads, downloader.DownloadTask{
						URL:      nativeInfo.URL,
						DestPath: nativeDest,
						SHA1:     nativeInfo.SHA1,
						Label:    filepath.Base(nativeDest),
					})
				}
				nativeJars = append(nativeJars, nativeDest)
			}
		}
	}
	return downloads, classpathEntries, nativeJars
}

func extractNatives(nativeJars []string, nativesDir string) error {
	_ = os.RemoveAll(nativesDir)
	for _, sub := range []string{"", "java", "jna", "lwjgl", "netty"} {
		if err := os.MkdirAll(filepath.Join(nativesDir, sub), 0o755); err != nil {
			return err
		}
	}

	absBase, err := filepath.Abs(nativesDir)
	if err != nil {
		return err
	}
	absPrefix := absBase + string(filepath.Separator)

	const maxNativeEntryBytes = 64 << 20
	for _, jarPath := range nativeJars {
		zr, err := zip.OpenReader(jarPath)
		if err != nil {
			return fmt.Errorf("не удалось открыть нативную библиотеку %s: %w", filepath.Base(jarPath), err)
		}
		for _, entry := range zr.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			name := entry.Name
			if strings.HasPrefix(name, "META-INF/") || strings.HasSuffix(name, ".git") || strings.HasSuffix(name, ".sha1") {
				continue
			}
			target := filepath.Join(absBase, filepath.FromSlash(name))
			if !strings.HasPrefix(filepath.Clean(target), absPrefix) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				_ = zr.Close()
				return err
			}
			rc, err := entry.Open()
			if err != nil {
				_ = zr.Close()
				return fmt.Errorf("не удалось прочитать %s из %s: %w", name, filepath.Base(jarPath), err)
			}
			data, err := io.ReadAll(io.LimitReader(rc, maxNativeEntryBytes+1))
			_ = rc.Close()
			if err != nil {
				_ = zr.Close()
				return err
			}
			if len(data) > maxNativeEntryBytes {
				_ = zr.Close()
				return fmt.Errorf("файл %s в %s превышает допустимый размер", name, filepath.Base(jarPath))
			}
			if err := os.WriteFile(target, data, 0o755); err != nil {
				_ = zr.Close()
				return err
			}
			if !strings.Contains(name, "/") {
				if err := os.WriteFile(filepath.Join(absBase, "java", name), data, 0o755); err != nil {
					_ = zr.Close()
					return err
				}
			}
		}
		_ = zr.Close()
	}
	return nil
}

var placeholderRe = regexp.MustCompile(`\$\{([^}]+)\}`)

func replacePlaceholders(str string, vars map[string]string) string {
	return placeholderRe.ReplaceAllStringFunc(str, func(full string) string {
		key := full[2 : len(full)-1]
		if val, ok := vars[key]; ok {
			return val
		}
		return full
	})
}

func expandArgumentList(rawItems []json.RawMessage, vars map[string]string, features map[string]bool) []string {
	var result []string
	for _, raw := range rawItems {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			result = append(result, replacePlaceholders(s, vars))
			continue
		}
		var obj struct {
			Rules []Rule          `json:"rules"`
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil || len(obj.Value) == 0 {
			continue
		}
		if !IsRuleAllowed(obj.Rules, features) {
			continue
		}
		var single string
		if err := json.Unmarshal(obj.Value, &single); err == nil {
			result = append(result, replacePlaceholders(single, vars))
			continue
		}
		var many []string
		if err := json.Unmarshal(obj.Value, &many); err == nil {
			for _, v := range many {
				result = append(result, replacePlaceholders(v, vars))
			}
		}
	}
	return result
}

func parseCustomJvmArgs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	inQuote := false
	hasToken := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"':
			inQuote = !inQuote
			hasToken = true
		case !inQuote && (c == ' ' || c == '\t' || c == '\r' || c == '\n'):
			if hasToken {
				out = append(out, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(c)
			hasToken = true
		}
	}
	if hasToken {
		out = append(out, cur.String())
	}
	return out
}

type assetObject struct {
	Hash string `json:"hash"`
}

func appendAssetDownloads(tasks []downloader.DownloadTask, assetsDir string, objects map[string]assetObject) []downloader.DownloadTask {
	// Multiple resource names can refer to the same content-addressed file.
	seen := make(map[string]bool, len(objects))
	for name, obj := range objects {
		hash := obj.Hash
		if len(hash) < 2 || seen[hash] {
			continue
		}
		seen[hash] = true
		tasks = append(tasks, downloader.DownloadTask{
			URL:      "https://resources.download.minecraft.net/" + hash[:2] + "/" + hash,
			DestPath: filepath.Join(assetsDir, "objects", hash[:2], hash),
			SHA1:     hash,
			Label:    name,
		})
	}
	return tasks
}

// Cached files can complete thousands of times per second. Keep the final update
// even if the whole batch completes within one display interval.
func downloadProgress(emit func(string, string, int)) func(downloader.BatchProgress) {
	var last time.Time
	return func(bp downloader.BatchProgress) {
		if bp.Completed < bp.Total && time.Since(last) < 100*time.Millisecond {
			return
		}
		last = time.Now()
		pct := 85
		if bp.Total > 0 {
			pct = 15 + (bp.Completed*70)/bp.Total
		}
		emit("download", fmt.Sprintf("Файлы (%d/%d) · %s", bp.Completed, bp.Total, bp.Label), pct)
	}
}

// PrepareAndLaunch downloads assets/libraries, extracts natives, and starts Minecraft.
func PrepareAndLaunch(
	ctx context.Context,
	versionID string,
	account store.Account,
	accessToken string,
	settings store.Config,
	serverIP string,
	onProgress func(modpack.Progress),
	onLog func(string),
	onExit func(code int, errMsg string),
) (*RunningGame, error) {
	gameDir := settings.GameDir
	userType := "legacy"
	switch account.Type {
	case "offline":
		accessToken = "0"
	case "drasl":
		if accessToken == "" {
			return nil, auth.ErrExpired
		}
		userType = "mojang"
	default:
		return nil, fmt.Errorf("неизвестный тип профиля")
	}
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		return nil, err
	}

	emitProgress := func(stage, msg string, pct int) {
		if onProgress != nil {
			onProgress(modpack.Progress{Stage: stage, Message: msg, Percent: pct})
		}
	}

	emitProgress("resolve", fmt.Sprintf("Чтение профиля версии %s...", versionID), 5)
	profile, err := ResolveVersionProfile(ctx, gameDir, versionID, nil)
	if err != nil {
		return nil, err
	}

	requiredJava := 25
	if profile.JavaVersion != nil && profile.JavaVersion.MajorVersion > requiredJava {
		requiredJava = profile.JavaVersion.MajorVersion
	}
	javaInfo, err := java.ResolveJavaForVersion(settings.JavaPath, requiredJava)
	if err != nil {
		return nil, err
	}
	if onLog != nil {
		onLog(fmt.Sprintf("[Launcher] Используется Java %d: %s\n", javaInfo.Major, javaInfo.Path))
	}

	serverAddr := strings.TrimSpace(serverIP)
	if serverAddr == "" {
		serverAddr = serverping.DefaultServerIP
	}
	shouldAutoJoin := serverAddr != ""

	features := map[string]bool{
		"has_custom_resolution":     settings.WindowWidth > 0 && settings.WindowHeight > 0,
		"is_demo_user":              false,
		"is_quick_play_multiplayer": shouldAutoJoin,
	}

	jarVersionID := profile.Jar
	if jarVersionID == "" {
		jarVersionID = profile.ID
	}
	clientJarPath := filepath.Join(gameDir, "versions", jarVersionID, jarVersionID+".jar")
	downloads, classpathEntries, nativeJars := collectLibraryDownloads(gameDir, profile.Libraries, features)

	if profile.Downloads != nil && profile.Downloads.Client != nil && profile.Downloads.Client.URL != "" {
		downloads = append(downloads, downloader.DownloadTask{
			URL:      profile.Downloads.Client.URL,
			DestPath: clientJarPath,
			SHA1:     profile.Downloads.Client.SHA1,
			Label:    jarVersionID + ".jar",
		})
	}

	assetsDir := filepath.Join(gameDir, "assets")
	assetIndexID := "legacy"
	if profile.AssetIndex != nil && profile.AssetIndex.ID != "" {
		assetIndexID = profile.AssetIndex.ID
	} else if profile.Assets != "" {
		assetIndexID = profile.Assets
	}

	if profile.AssetIndex != nil && profile.AssetIndex.URL != "" {
		emitProgress("assets", fmt.Sprintf("Проверка индекса ресурсов (%s)...", assetIndexID), 12)
		indexPath := filepath.Join(assetsDir, "indexes", assetIndexID+".json")
		if _, err := downloader.DownloadFile(ctx, profile.AssetIndex.URL, indexPath, profile.AssetIndex.SHA1); err != nil {
			return nil, err
		}
		indexBytes, err := os.ReadFile(indexPath)
		if err != nil {
			return nil, err
		}
		var idxData struct {
			Objects map[string]assetObject `json:"objects"`
		}
		if err := json.Unmarshal(indexBytes, &idxData); err != nil {
			return nil, err
		}
		downloads = appendAssetDownloads(downloads, assetsDir, idxData.Objects)
	}

	emitProgress("download", fmt.Sprintf("Проверка и загрузка файлов (0 / %d)...", len(downloads)), 15)
	if err := downloader.DownloadBatch(ctx, downloads, 6, downloadProgress(emitProgress)); err != nil {
		return nil, err
	}

	nativesDir := filepath.Join(gameDir, "natives", versionID)
	emitProgress("natives", "Распаковка нативных библиотек...", 90)
	if err := extractNatives(nativeJars, nativesDir); err != nil {
		return nil, err
	}

	cpList := append([]string(nil), classpathEntries...)
	if _, err := os.Stat(clientJarPath); err != nil {
		return nil, fmt.Errorf("не найден файл клиента Minecraft %s.jar: %w", jarVersionID, err)
	}
	cpList = append(cpList, clientJarPath)
	classpath := strings.Join(cpList, string(os.PathListSeparator))

	winW := settings.WindowWidth
	if winW <= 0 {
		winW = 854
	}
	winH := settings.WindowHeight
	if winH <= 0 {
		winH = 480
	}
	versionType := profile.Type
	if versionType == "" {
		versionType = "release"
	}

	vars := map[string]string{
		"auth_player_name":     account.Username,
		"version_name":         versionID,
		"game_directory":       gameDir,
		"assets_root":          assetsDir,
		"assets_index_name":    assetIndexID,
		"auth_uuid":            strings.ReplaceAll(account.UUID, "-", ""),
		"auth_access_token":    accessToken,
		"clientid":             "aetheris-launcher",
		"auth_xuid":            "0",
		"user_type":            userType,
		"version_type":         versionType,
		"user_properties":      "{}",
		"natives_directory":    nativesDir,
		"launcher_name":        "Aetheris",
		"launcher_version":     buildinfo.Version,
		"classpath":            classpath,
		"classpath_separator":  string(os.PathListSeparator),
		"library_directory":    filepath.Join(gameDir, "libraries"),
		"resolution_width":     strconv.Itoa(winW),
		"resolution_height":    strconv.Itoa(winH),
		"quickPlayMultiplayer": serverAddr,
	}

	var jvmArgs []string
	var gameArgs []string

	if profile.Arguments != nil {
		jvmArgs = expandArgumentList(profile.Arguments.JVM, vars, features)
		hasCP := false
		for _, a := range jvmArgs {
			if a == "-cp" || a == "-classpath" {
				hasCP = true
				break
			}
		}
		if !hasCP {
			jvmArgs = append(jvmArgs, "-cp", classpath)
		}
		gameArgs = expandArgumentList(profile.Arguments.Game, vars, features)
	} else {
		jvmArgs = []string{
			"-Djava.library.path=" + nativesDir,
			"-cp",
			classpath,
		}
		for _, tok := range strings.Fields(profile.MinecraftArguments) {
			gameArgs = append(gameArgs, replacePlaceholders(tok, vars))
		}
		if features["has_custom_resolution"] {
			gameArgs = append(gameArgs, "--width", vars["resolution_width"], "--height", vars["resolution_height"])
		}
	}

	if shouldAutoJoin {
		hasQP := false
		for _, a := range gameArgs {
			if a == "--quickPlayMultiplayer" {
				hasQP = true
				break
			}
		}
		if !hasQP {
			gameArgs = append(gameArgs, "--quickPlayMultiplayer", serverAddr)
		}
	}

	ramMin := settings.RamMinMb
	if ramMin < 512 {
		ramMin = 1024
	}
	ramMax := settings.RamMaxMb
	if ramMax < ramMin {
		ramMax = ramMin
	}
	customJvm := parseCustomJvmArgs(settings.JvmArgs)

	var finalArgs []string
	if account.Type == "drasl" {
		emitProgress("agent", "Проверка authlib-injector…", 95)
		agent, err := auth.EnsureInjector(ctx, gameDir)
		if err != nil {
			return nil, err
		}
		finalArgs = append(finalArgs, "-Dauthlibinjector.noLogFile=true", "-javaagent:"+agent+"="+auth.DraslURL)
		if onLog != nil {
			onLog = redactToken(onLog, accessToken)
		}
	}
	finalArgs = append(finalArgs, fmt.Sprintf("-Xms%dM", ramMin), fmt.Sprintf("-Xmx%dM", ramMax))
	finalArgs = append(finalArgs, customJvm...)
	finalArgs = append(finalArgs, jvmArgs...)
	finalArgs = append(finalArgs, profile.MainClass)
	finalArgs = append(finalArgs, gameArgs...)

	emitProgress("launch", fmt.Sprintf("Запуск Minecraft %s...", versionID), 100)
	if onLog != nil {
		onLog(fmt.Sprintf("[Launcher] Запуск %s с памятью %dM–%dM...\n", profile.MainClass, ramMin, ramMax))
		if shouldAutoJoin {
			onLog(fmt.Sprintf("[Launcher] Автовход на сервер: %s\n", serverAddr))
		}
	}

	if err := ensureCommunityServer(gameDir); err != nil {
		return nil, fmt.Errorf("список серверов: %w", err)
	}
	detach := settings.AfterLaunchAction == "close"
	if detach {
		onLog = nil
	}
	return spawnMinecraft(javaInfo.Path, finalArgs, gameDir, detach, onLog, onExit)
}

func redactToken(log func(string), token string) func(string) {
	return func(line string) { log(strings.ReplaceAll(line, token, "[скрыто]")) }
}

func spawnMinecraft(javaBin string, args []string, gameDir string, detach bool, onLog func(string), onExit func(int, string)) (*RunningGame, error) {
	cmd := exec.Command(javaBin, args...)
	cmd.Dir = gameDir
	platform.HideProcessWindow(cmd)
	if detach {
		detachProcess(cmd)
	}

	var stdout, stderr io.ReadCloser
	var err error
	if onLog != nil {
		stdout, err = cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		stderr, err = cmd.StderrPipe()
		if err != nil {
			stdout.Close()
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		if onLog != nil {
			onLog(fmt.Sprintf("[Launcher ERROR] %v\n", err))
		}
		return nil, err
	}

	rg := &RunningGame{cmd: cmd, done: make(chan struct{})}
	var wg sync.WaitGroup
	pipeReader := func(r io.Reader) {
		defer wg.Done()
		// Redact whole lines before forwarding them, even if a token spans reads.
		reader := bufio.NewReader(r)
		for {
			line, err := reader.ReadString('\n')
			if line != "" && onLog != nil {
				onLog(line)
			}
			if err != nil {
				return
			}
		}
	}
	if onLog != nil {
		wg.Add(2)
		go pipeReader(stdout)
		go pipeReader(stderr)
	}

	go func() {
		defer close(rg.done)
		wg.Wait()
		waitErr := cmd.Wait()
		code := 0
		var errMsg string
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else {
				code = -1
				errMsg = waitErr.Error()
			}
		}
		if onLog != nil {
			onLog(fmt.Sprintf("\n[Launcher] Процесс Minecraft завершился (код %d).\n", code))
		}
		if onExit != nil {
			onExit(code, errMsg)
		}
	}()

	return rg, nil
}
