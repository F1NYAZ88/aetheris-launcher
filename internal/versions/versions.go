package versions

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"aetheris-launcher/internal/buildinfo"
	"aetheris-launcher/internal/downloader"
	"aetheris-launcher/internal/modpack"
)

const (
	mojangManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	fabricMetaURL     = "https://meta.fabricmc.net/v2"
)

// InstalledVersion represents an entry discovered under <gameDir>/versions.
type InstalledVersion struct {
	ID           string  `json:"id"`
	Type         string  `json:"type"`
	InheritsFrom *string `json:"inheritsFrom"`
	Loader       string  `json:"loader"`
	ReleaseTime  string  `json:"releaseTime"`
}

// FabricLoaderInfo describes one Fabric loader release.
type FabricLoaderInfo struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

type mojangManifest struct {
	Latest struct {
		Release  string `json:"release"`
		Snapshot string `json:"snapshot"`
	} `json:"latest"`
	Versions []struct {
		ID          string `json:"id"`
		Type        string `json:"type"`
		ReleaseTime string `json:"releaseTime"`
		URL         string `json:"url"`
		SHA1        string `json:"sha1"`
	} `json:"versions"`
}

var (
	manifestMu    sync.Mutex
	cachedManif   *mojangManifest
	cachedManifAt time.Time
)

func fetchJSON(ctx context.Context, rawURL string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	resp, err := downloader.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ошибка запроса %s: HTTP %d", rawURL, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func getMojangManifest(ctx context.Context, forceRefresh bool) (*mojangManifest, error) {
	manifestMu.Lock()
	if !forceRefresh && cachedManif != nil && time.Since(cachedManifAt) < 5*time.Minute {
		m := cachedManif
		manifestMu.Unlock()
		return m, nil
	}
	manifestMu.Unlock()

	var m mojangManifest
	if err := fetchJSON(ctx, mojangManifestURL, &m); err != nil {
		return nil, err
	}
	manifestMu.Lock()
	cachedManif = &m
	cachedManifAt = time.Now()
	manifestMu.Unlock()
	return &m, nil
}

func detectLoaderType(id, mainClass string) string {
	lID := strings.ToLower(id)
	lMain := strings.ToLower(mainClass)
	if strings.Contains(lID, "fabric") || strings.Contains(lMain, "fabricmc") {
		return "fabric"
	}
	if strings.Contains(lID, "forge") || strings.Contains(lMain, "minecraftforge") || strings.Contains(lMain, "cpw.mods") {
		return "forge"
	}
	return "vanilla"
}

// GetInstalledVersions lists all installed version profiles under <gameDir>/versions.
func GetInstalledVersions(gameDir string) []InstalledVersion {
	versionsDir := filepath.Join(gameDir, "versions")
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return []InstalledVersion{}
	}

	results := make([]InstalledVersion, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		jsonPath := filepath.Join(versionsDir, entry.Name(), entry.Name()+".json")
		raw, err := os.ReadFile(jsonPath)
		if err != nil {
			continue
		}
		var parsed struct {
			ID           string  `json:"id"`
			Type         string  `json:"type"`
			InheritsFrom *string `json:"inheritsFrom"`
			MainClass    string  `json:"mainClass"`
			ReleaseTime  string  `json:"releaseTime"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			continue
		}
		id := parsed.ID
		if id == "" {
			id = entry.Name()
		}
		typ := parsed.Type
		if typ == "" {
			typ = "release"
		}
		results = append(results, InstalledVersion{
			ID:           id,
			Type:         typ,
			InheritsFrom: parsed.InheritsFrom,
			Loader:       detectLoaderType(id, parsed.MainClass),
			ReleaseTime:  parsed.ReleaseTime,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].ID > results[j].ID
	})
	return results
}

// EnsureVanillaVersionJson ensures <gameDir>/versions/<id>/<id>.json exists on disk.
func EnsureVanillaVersionJson(ctx context.Context, gameDir, mcVersionID string) ([]byte, error) {
	jsonPath := filepath.Join(gameDir, "versions", mcVersionID, mcVersionID+".json")
	if raw, err := os.ReadFile(jsonPath); err == nil {
		return raw, nil
	}

	manifest, err := getMojangManifest(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, v := range manifest.Versions {
		if v.ID == mcVersionID {
			if _, err := downloader.DownloadFile(ctx, v.URL, jsonPath, v.SHA1); err != nil {
				return nil, err
			}
			return os.ReadFile(jsonPath)
		}
	}
	return nil, fmt.Errorf("версия Minecraft %q не найдена в манифесте Mojang", mcVersionID)
}

// GetFabricLoaders queries Fabric Meta for loader versions supporting mcVersion.
func GetFabricLoaders(ctx context.Context, mcVersion string) ([]FabricLoaderInfo, error) {
	u := fmt.Sprintf("%s/versions/loader/%s", fabricMetaURL, url.PathEscape(mcVersion))
	var items []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := fetchJSON(ctx, u, &items); err != nil {
		return nil, err
	}
	out := make([]FabricLoaderInfo, 0, len(items))
	for _, item := range items {
		out = append(out, FabricLoaderInfo{Version: item.Loader.Version, Stable: item.Loader.Stable})
	}
	return out, nil
}

// InstallFabricVersion writes a Fabric version JSON inheriting from mcVersion.
func InstallFabricVersion(ctx context.Context, gameDir, mcVersion, loaderVersion string, onProgress func(modpack.Progress)) (string, error) {
	if onProgress != nil {
		onProgress(modpack.Progress{Stage: "fabric", Message: fmt.Sprintf("Подготовка базовой версии %s...", mcVersion), Percent: 15})
	}
	if _, err := EnsureVanillaVersionJson(ctx, gameDir, mcVersion); err != nil {
		return "", err
	}

	targetLoader := loaderVersion
	if targetLoader == "" {
		loaders, err := GetFabricLoaders(ctx, mcVersion)
		if err != nil {
			return "", err
		}
		if len(loaders) == 0 {
			return "", fmt.Errorf("для Minecraft %s нет доступных версий Fabric Loader", mcVersion)
		}
		targetLoader = loaders[0].Version
		for _, l := range loaders {
			if l.Stable {
				targetLoader = l.Version
				break
			}
		}
	}

	if onProgress != nil {
		onProgress(modpack.Progress{Stage: "fabric", Message: fmt.Sprintf("Загрузка профиля Fabric %s...", targetLoader), Percent: 60})
	}

	profileURL := fmt.Sprintf("%s/versions/loader/%s/%s/profile/json", fabricMetaURL, url.PathEscape(mcVersion), url.PathEscape(targetLoader))
	var profileRaw map[string]any
	if err := fetchJSON(ctx, profileURL, &profileRaw); err != nil {
		return "", err
	}

	versionID, _ := profileRaw["id"].(string)
	if versionID == "" {
		versionID = fmt.Sprintf("fabric-loader-%s-%s", targetLoader, mcVersion)
	}
	versionDir := filepath.Join(gameDir, "versions", versionID)
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		return "", err
	}
	pretty, err := json.MarshalIndent(profileRaw, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(versionDir, versionID+".json"), pretty, 0o644); err != nil {
		return "", err
	}

	if onProgress != nil {
		onProgress(modpack.Progress{Stage: "fabric", Message: fmt.Sprintf("Fabric %s установлен!", versionID), Percent: 100})
	}
	return versionID, nil
}

// EnsureTargetFabricInstalled ensures Minecraft 26.3 + Fabric Loader are installed in gameDir.
func EnsureTargetFabricInstalled(ctx context.Context, gameDir string, onProgress func(modpack.Progress)) (string, error) {
	installed := GetInstalledVersions(gameDir)
	for _, v := range installed {
		if v.Loader == "fabric" && ((v.InheritsFrom != nil && *v.InheritsFrom == modpack.TargetMCVersion) || strings.HasSuffix(v.ID, "-"+modpack.TargetMCVersion)) {
			return v.ID, nil
		}
	}
	return InstallFabricVersion(ctx, gameDir, modpack.TargetMCVersion, "", onProgress)
}
