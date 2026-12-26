package modpack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aetheris-launcher/internal/buildinfo"
	"aetheris-launcher/internal/downloader"
)

const (
	TargetMCVersion = "26.3"
	TargetLoader    = "fabric"
	modrinthAPI     = "https://api.modrinth.com/v2"
	userAgent       = buildinfo.UserAgent + " (community-26.3)"
)

// CuratedMod defines one mod in the built-in 26.3 Fabric pack.
type CuratedMod struct {
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Required       bool   `json:"required"`
	DefaultEnabled bool   `json:"defaultEnabled"`
	Description    string `json:"description"`
}

// TrackedModFile represents a resolved Modrinth file saved in manifest.
type TrackedModFile struct {
	Slug          string `json:"slug"`
	ProjectID     string `json:"projectId"`
	VersionNumber string `json:"versionNumber"`
	Filename      string `json:"filename"`
	URL           string `json:"url"`
	SHA1          string `json:"sha1,omitempty"`
}

// SavedManifest stores the last synced 26.3 modpack state.
type SavedManifest struct {
	MCVersion     string           `json:"mcVersion"`
	Loader        string           `json:"loader"`
	UpdatedAt     string           `json:"updatedAt"`
	SelectedSlugs []string         `json:"selectedSlugs"`
	Files         []TrackedModFile `json:"files"`
}

// Status is returned to the renderer for rendering mod toggles and jar chips.
type Status struct {
	MCVersion       string       `json:"mcVersion"`
	Loader          string       `json:"loader"`
	Mods            []CuratedMod `json:"mods"`
	EnabledSlugs    []string     `json:"enabledSlugs"`
	LastSyncedAt    *string      `json:"lastSyncedAt"`
	SyncedFileCount int          `json:"syncedFileCount"`
	InstalledJars   []string     `json:"installedJars"`
}

// Progress reports modpack sync progress.
type Progress struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
	Percent int    `json:"percent"`
}

// CuratedMods mirrors the curated 26.3 optimization + QoL mod list.
var CuratedMods = []CuratedMod{
	// Optimization
	{Slug: "fabric-api", Name: "Fabric API", Category: "optimization", Required: true, DefaultEnabled: true, Description: "Базовая библиотека, необходимая для большинства Fabric-модов."},
	{Slug: "sodium", Name: "Sodium", Category: "optimization", Required: true, DefaultEnabled: true, Description: "Мощнейшая оптимизация рендеринга: высокий FPS и меньше микрофризов."},
	{Slug: "lithium", Name: "Lithium", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Оптимизация физики, тиков, ИИ мобов и загрузки мира без изменения ваниллы."},
	{Slug: "ferrite-core", Name: "FerriteCore", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Заметно снижает потребление оперативной памяти (RAM) игрой."},
	{Slug: "entityculling", Name: "Entity Culling", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Отключает рендер мобов, сундуков и табличек за стенами вне поля зрения."},
	{Slug: "immediatelyfast", Name: "ImmediatelyFast", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Ускоряет отрисовку интерфейса, текста, частиц и сущностей на CPU."},
	{Slug: "dynamic-fps", Name: "Dynamic FPS", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Снижает нагрузку на процессор и видеокарту, когда окно игры свёрнуто."},
	{Slug: "moreculling", Name: "More Culling", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Дополнительное отсечение невидимых граней декоративных блоков."},
	{Slug: "krypton", Name: "Krypton", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Оптимизация сетевого стека для стабильного пинга на сервере."},
	{Slug: "badoptimizations", Name: "BadOptimizations", Category: "optimization", Required: false, DefaultEnabled: true, Description: "Набор микро-оптимизаций клиента: кэш расчётов света, неба и отладки."},

	// Client QoL, Visuals & Audio
	{Slug: "modmenu", Name: "Mod Menu", Category: "qol", Required: false, DefaultEnabled: true, Description: "Удобное меню списка и настроек установленных модов прямо в игре."},
	{Slug: "reeses-sodium-options", Name: "Reese's Sodium Options", Category: "qol", Required: false, DefaultEnabled: true, Description: "Улучшенное прокручиваемое меню настроек графики Sodium."},
	{Slug: "sodium-extra", Name: "Sodium Extra", Category: "qol", Required: false, DefaultEnabled: true, Description: "Дополнительные настройки частиц, тумана, анимаций и FPS-счётчика."},
	{Slug: "mouse-tweaks", Name: "Mouse Tweaks", Category: "qol", Required: false, DefaultEnabled: true, Description: "Быстрое перетаскивание, сбор и перекладывание предметов в инвентаре и сундуках."},
	{Slug: "shulker-box-tooltip", Name: "Shulker Box Tooltip", Category: "qol", Required: false, DefaultEnabled: true, Description: "Предпросмотр содержимого шалкеров и мешков при наведении курсора."},
	{Slug: "xaeros-world-map", Name: "Xaero's World Map", Category: "qol", Required: false, DefaultEnabled: true, Description: "Полноэкранная карта мира (открывается по кнопке M) без мини-карты на экране."},
	{Slug: "simple-voice-chat", Name: "Simple Voice Chat", Category: "qol", Required: false, DefaultEnabled: true, Description: "Внутриигровой голосовой чат по расстоянию до игроков (требуется и на сервере)."},
	{Slug: "emotecraft", Name: "Emotecraft", Category: "qol", Required: false, DefaultEnabled: true, Description: "Эмоции и анимации персонажей для совместной игры и ивентов."},
	{Slug: "jade", Name: "Jade", Category: "qol", Required: false, DefaultEnabled: true, Description: "Информативная подсказка о блоке, сундуке или мобе под прицелом."},
	{Slug: "appleskin", Name: "AppleSkin", Category: "qol", Required: false, DefaultEnabled: true, Description: "Показывает сколько голода и насыщения восстановит еда в руке."},
	{Slug: "zoomify", Name: "Zoomify", Category: "qol", Required: false, DefaultEnabled: true, Description: "Плавный зум камеры с регулировкой приближения колёсиком мыши."},
	{Slug: "chat-heads", Name: "Chat Heads", Category: "qol", Required: false, DefaultEnabled: true, Description: "Отображает головы скинов игроков рядом с их сообщениями в чате."},
	{Slug: "betterf3", Name: "BetterF3", Category: "qol", Required: false, DefaultEnabled: true, Description: "Чистый, цветной и настраиваемый экран отладки F3 вместо громоздкой стены текста."},
	{Slug: "3dskinlayers", Name: "3D Skin Layers", Category: "qol", Required: false, DefaultEnabled: true, Description: "Делает второй слой скина игроков объёмным (3D) вместо плоского."},
	{Slug: "not-enough-animations", Name: "Not Enough Animations", Category: "qol", Required: false, DefaultEnabled: true, Description: "Добавляет плавные анимации от третьего лица (еда, карта, гребля, лестница)."},
	{Slug: "lambdynamiclights", Name: "LambDynamicLights", Category: "qol", Required: false, DefaultEnabled: true, Description: "Динамическое освещение от факелов и светящихся предметов в руке или на земле."},
	{Slug: "continuity", Name: "Continuity", Category: "qol", Required: false, DefaultEnabled: true, Description: "Соединённые безрамочные текстуры стекла, книжных полок и песчаника."},
	{Slug: "visuality", Name: "Visuality", Category: "qol", Required: false, DefaultEnabled: true, Description: "Атмосферные клиентские частицы: блеск кристаллов, искры и брызги."},
	{Slug: "sound-physics-remastered", Name: "Sound Physics Remastered", Category: "qol", Required: false, DefaultEnabled: true, Description: "Реалистичная акустика, эхо в пещерах и приглушение звуков за стенами."},
	{Slug: "iris", Name: "Iris Shaders", Category: "qol", Required: false, DefaultEnabled: false, Description: "Поддержка шейдеров поверх Sodium (включите, если планируете шейдеры)."},
}

// DefaultEnabledModSlugs returns slugs enabled by default.
func DefaultEnabledModSlugs() []string {
	var out []string
	for _, m := range CuratedMods {
		if m.Required || m.DefaultEnabled {
			out = append(out, m.Slug)
		}
	}
	return out
}

func getManifestPath(gameDir string) string {
	return filepath.Join(gameDir, fmt.Sprintf("aetheris-%s-mods.json", TargetMCVersion))
}

func readSavedManifest(gameDir string) *SavedManifest {
	raw, err := os.ReadFile(getManifestPath(gameDir))
	if err != nil {
		return nil
	}
	var m SavedManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return &m
}

type modrinthVersion struct {
	ProjectID     string `json:"project_id"`
	VersionNumber string `json:"version_number"`
	VersionType   string `json:"version_type"`
	Files         []struct {
		Filename string `json:"filename"`
		URL      string `json:"url"`
		Primary  bool   `json:"primary"`
		Hashes   struct {
			SHA1 string `json:"sha1"`
		} `json:"hashes"`
	} `json:"files"`
	Dependencies []struct {
		ProjectID      string `json:"project_id"`
		DependencyType string `json:"dependency_type"`
	} `json:"dependencies"`
}

func fetchModrinthVersions(ctx context.Context, projectOrSlug string) ([]modrinthVersion, error) {
	loadersJSON, _ := json.Marshal([]string{TargetLoader})
	versionsJSON, _ := json.Marshal([]string{TargetMCVersion})
	u := fmt.Sprintf(
		"%s/project/%s/version?loaders=%s&game_versions=%s",
		modrinthAPI,
		url.PathEscape(projectOrSlug),
		url.QueryEscape(string(loadersJSON)),
		url.QueryEscape(string(versionsJSON)),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := downloader.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Modrinth HTTP %d (%s)", resp.StatusCode, u)
	}
	var out []modrinthVersion
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func pickBestVersion(versions []modrinthVersion) *modrinthVersion {
	if len(versions) == 0 {
		return nil
	}
	for i := range versions {
		if versions[i].VersionType == "release" {
			return &versions[i]
		}
	}
	for i := range versions {
		if versions[i].VersionType == "beta" {
			return &versions[i]
		}
	}
	return &versions[0]
}

const modConcurrency = 4

func fetchModBatch(ctx context.Context, batch []string) ([]*modrinthVersion, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	chosen := make([]*modrinthVersion, len(batch))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(modConcurrency, len(batch)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(batch) {
					return
				}
				versions, err := fetchModrinthVersions(ctx, batch[i])
				if err != nil {
					cancel(fmt.Errorf("Modrinth (%s): %w", batch[i], err))
					return
				}
				chosen[i] = pickBestVersion(versions)
			}
		})
	}
	wg.Wait()
	return chosen, context.Cause(ctx)
}

// Resolve each layer of dependencies in parallel. Merge results in request order
// so aliases, cycles and shared dependencies never schedule duplicate downloads.
func resolveMods(ctx context.Context, selected []string, onProgress func(Progress), onLog func(string)) ([]TrackedModFile, error) {
	required := make(map[string]bool)
	for _, m := range CuratedMods {
		required[m.Slug] = m.Required
	}
	visited := make(map[string]bool)
	resolved := make(map[string]bool)
	var files []TrackedModFile
	for pending := selected; len(pending) > 0; {
		var batch []string
		for _, id := range pending {
			if !visited[id] {
				visited[id] = true
				batch = append(batch, id)
			}
		}
		pending = nil
		if len(batch) == 0 {
			break
		}
		chosen, err := fetchModBatch(ctx, batch)
		if err != nil {
			return nil, err
		}
		for i, v := range chosen {
			id := batch[i]
			if v == nil || len(v.Files) == 0 {
				if required[id] {
					return nil, fmt.Errorf("для %s нет сборки под Minecraft %s", id, TargetMCVersion)
				}
				if onLog != nil {
					onLog(fmt.Sprintf("[Modpack] Мод %q пока не имеет сборки под %s (пропущен).\n", id, TargetMCVersion))
				}
				continue
			}

			if resolved[v.ProjectID] {
				continue
			}
			resolved[v.ProjectID] = true
			visited[v.ProjectID] = true
			file := v.Files[0]
			for _, f := range v.Files {
				if f.Primary {
					file = f
					break
				}
			}
			files = append(files, TrackedModFile{
				Slug: id, ProjectID: v.ProjectID, VersionNumber: v.VersionNumber,
				Filename: file.Filename, URL: file.URL, SHA1: file.Hashes.SHA1,
			})
			for _, dep := range v.Dependencies {
				if dep.DependencyType == "required" && dep.ProjectID != "" {
					required[dep.ProjectID] = true
					pending = append(pending, dep.ProjectID)
				}
			}
		}
		if onProgress != nil {
			onProgress(Progress{Stage: "mods", Message: fmt.Sprintf("Найдено файлов на Modrinth: %d", len(files)), Percent: 20})
		}
	}
	return files, nil
}

var incompatibleMC262Re = regexp.MustCompile(`(?:^|[-_+.\s])(?:mc)?26\.2(?:[-_+.\s]|\.jar$)`)

func quarantineIncompatibleJars(modsDir string, onLog func(string)) {
	entries, err := os.ReadDir(modsDir)
	if err != nil {
		return
	}
	backupDir := filepath.Join(modsDir, "..", "mods-incompatible-backup")
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jar") {
			continue
		}
		lower := strings.ToLower(entry.Name())
		isOld262 := !strings.Contains(lower, "26.3") && incompatibleMC262Re.MatchString(lower)
		if isOld262 ||
			strings.Contains(lower, "vulkancompat") ||
			strings.Contains(lower, "xaeros_minimap") ||
			strings.Contains(lower, "xaeros-minimap") {
			if err := os.MkdirAll(backupDir, 0o755); err != nil {
				if onLog != nil {
					onLog(fmt.Sprintf("[Modpack] Не удалось создать папку резервной копии для %q: %v\n", entry.Name(), err))
				}
				continue
			}
			if err := os.Rename(filepath.Join(modsDir, entry.Name()), filepath.Join(backupDir, entry.Name())); err != nil {
				if onLog != nil {
					onLog(fmt.Sprintf("[Modpack] Не удалось переместить несовместимый файл %q: %v\n", entry.Name(), err))
				}
				continue
			}
			if onLog != nil {
				onLog(fmt.Sprintf("[Modpack] Перемещён несовместимый файл %q в mods-incompatible-backup.\n", entry.Name()))
			}
		}
	}
}

const syncCacheTTL = 24 * time.Hour

func isPackAlreadySynced(gameDir string, saved *SavedManifest, enabledSlugs []string) bool {
	if saved == nil || saved.MCVersion != TargetMCVersion || saved.Loader != TargetLoader || len(saved.Files) == 0 {
		return false
	}
	if updatedAt, err := time.Parse(time.RFC3339, saved.UpdatedAt); err != nil || time.Since(updatedAt) >= syncCacheTTL {
		return false
	}
	savedSet := make(map[string]bool, len(saved.SelectedSlugs))
	for _, s := range saved.SelectedSlugs {
		savedSet[s] = true
	}
	reqSet := make(map[string]bool, len(enabledSlugs))
	for _, s := range enabledSlugs {
		reqSet[s] = true
	}
	if len(savedSet) != len(reqSet) {
		return false
	}
	for s := range reqSet {
		if !savedSet[s] {
			return false
		}
	}
	modsDir := filepath.Join(gameDir, "mods")
	for _, item := range saved.Files {
		if !downloader.FileMatchesSHA1(filepath.Join(modsDir, item.Filename), item.SHA1) {
			return false
		}
	}
	return true
}

// SyncModpackTarget resolves and downloads curated 26.3 Fabric mods into <gameDir>/mods.
func SyncModpackTarget(
	ctx context.Context,
	gameDir string,
	enabledSlugs []string,
	forceRefresh bool,
	onProgress func(Progress),
	onLog func(string),
) (*SavedManifest, error) {
	modsDir := filepath.Join(gameDir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, err
	}
	quarantineIncompatibleJars(modsDir, onLog)

	validSlugs := make(map[string]bool, len(CuratedMods))
	for _, m := range CuratedMods {
		validSlugs[m.Slug] = true
	}
	sourceSlugs := enabledSlugs
	if sourceSlugs == nil {
		sourceSlugs = DefaultEnabledModSlugs()
	}

	seen := make(map[string]bool)
	var normalized []string
	for _, m := range CuratedMods {
		if m.Required && !seen[m.Slug] {
			seen[m.Slug] = true
			normalized = append(normalized, m.Slug)
		}
	}
	for _, s := range sourceSlugs {
		if validSlugs[s] && !seen[s] {
			seen[s] = true
			normalized = append(normalized, s)
		}
	}

	prev := readSavedManifest(gameDir)
	if !forceRefresh && isPackAlreadySynced(gameDir, prev, normalized) {
		if onProgress != nil {
			onProgress(Progress{Stage: "mods", Message: fmt.Sprintf("Моды %s проверены и готовы.", TargetMCVersion), Percent: 10})
		}
		return prev, nil
	}

	if onProgress != nil {
		onProgress(Progress{Stage: "mods", Message: fmt.Sprintf("Поиск актуальных модов %s на Modrinth...", TargetMCVersion), Percent: 5})
	}
	if onLog != nil {
		onLog(fmt.Sprintf("[Modpack] Синхронизация сборки %s (%d выбранных модов)...\n", TargetMCVersion, len(normalized)))
	}

	targetFiles, err := resolveMods(ctx, normalized, onProgress, onLog)
	if err != nil {
		return nil, err
	}
	// Stage new files separately. A failed transfer must not leave a mix of old
	// and new versions in the directory that Fabric scans on the next launch.
	staging, err := os.MkdirTemp(modsDir, ".aetheris-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	targetNames := make(map[string]bool, len(targetFiles))
	tasks := make([]downloader.DownloadTask, 0, len(targetFiles))
	for _, item := range targetFiles {
		if !filepath.IsLocal(item.Filename) || filepath.Base(item.Filename) != item.Filename || targetNames[item.Filename] {
			return nil, fmt.Errorf("некорректное или повторяющееся имя мода: %q", item.Filename)
		}
		targetNames[item.Filename] = true
		if downloader.FileMatchesSHA1(filepath.Join(modsDir, item.Filename), item.SHA1) {
			continue
		}
		tasks = append(tasks, downloader.DownloadTask{
			URL: item.URL, DestPath: filepath.Join(staging, item.Filename), SHA1: item.SHA1,
		})
	}
	err = downloader.DownloadBatch(ctx, tasks, modConcurrency, func(p downloader.BatchProgress) {
		if onProgress != nil && p.Total > 0 {
			onProgress(Progress{
				Stage: "mods", Percent: 25 + p.Completed*35/p.Total,
				Message: fmt.Sprintf("Моды (%d/%d) · %s", p.Completed, p.Total, p.Label),
			})
		}
	})
	if err != nil {
		return nil, err
	}

	type movedEntry struct {
		dst    string
		backup string
	}
	moved := make([]movedEntry, 0, len(tasks))
	rollback := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			m := moved[i]
			if m.backup != "" {
				_ = os.Rename(m.backup, m.dst)
			} else {
				_ = os.Remove(m.dst)
			}
		}
	}
	for _, task := range tasks {
		name := filepath.Base(task.DestPath)
		dst := filepath.Join(modsDir, name)
		backup := ""
		if _, err := os.Stat(dst); err == nil {
			backup = filepath.Join(staging, "bak-"+name)
			if err := os.Rename(dst, backup); err != nil {
				rollback()
				return nil, err
			}
		}
		if err := os.Rename(task.DestPath, dst); err != nil {
			if backup != "" {
				_ = os.Rename(backup, dst)
			}
			rollback()
			return nil, err
		}
		moved = append(moved, movedEntry{dst: dst, backup: backup})
		if onLog != nil {
			onLog(fmt.Sprintf("[Modpack] Скачан %s\n", name))
		}
	}

	if prev != nil {
		for _, oldFile := range prev.Files {
			if !targetNames[oldFile.Filename] && filepath.IsLocal(oldFile.Filename) && filepath.Base(oldFile.Filename) == oldFile.Filename {
				if err := os.Remove(filepath.Join(modsDir, oldFile.Filename)); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				if onLog != nil {
					onLog(fmt.Sprintf("[Modpack] Удалён отключённый/устаревший мод: %s\n", oldFile.Filename))
				}
			}
		}
	}

	savedPayload := SavedManifest{
		MCVersion:     TargetMCVersion,
		Loader:        TargetLoader,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
		SelectedSlugs: normalized,
		Files:         targetFiles,
	}
	raw, err := json.MarshalIndent(savedPayload, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(getManifestPath(gameDir), raw, 0o644); err != nil {
		return nil, err
	}
	if onLog != nil {
		onLog(fmt.Sprintf("[Modpack] Сборка готова: активно %d файлов модов для %s.\n", len(targetFiles), TargetMCVersion))
	}
	return &savedPayload, nil
}

// GetModpackStatus returns curated mod definitions plus currently installed .jar files.
func GetModpackStatus(gameDir string, enabledSlugs []string) Status {
	saved := readSavedManifest(gameDir)
	modsDir := filepath.Join(gameDir, "mods")
	installedJars := make([]string, 0)
	if entries, err := os.ReadDir(modsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".jar") {
				installedJars = append(installedJars, e.Name())
			}
		}
		sort.Strings(installedJars)
	}

	var lastSynced *string
	var syncedCount int
	if saved != nil {
		if saved.UpdatedAt != "" {
			ts := saved.UpdatedAt
			lastSynced = &ts
		}
		syncedCount = len(saved.Files)
	}

	slugs := enabledSlugs
	if slugs == nil {
		slugs = DefaultEnabledModSlugs()
	} else {
		valid := make(map[string]bool, len(CuratedMods))
		for _, m := range CuratedMods {
			valid[m.Slug] = true
		}
		seen := make(map[string]bool, len(slugs))
		filtered := make([]string, 0, len(slugs))
		for _, s := range slugs {
			if valid[s] && !seen[s] {
				seen[s] = true
				filtered = append(filtered, s)
			}
		}
		slugs = filtered
	}

	return Status{
		MCVersion:       TargetMCVersion,
		Loader:          TargetLoader,
		Mods:            CuratedMods,
		EnabledSlugs:    slugs,
		LastSyncedAt:    lastSynced,
		SyncedFileCount: syncedCount,
		InstalledJars:   installedJars,
	}
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".aetheris-manifest-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
