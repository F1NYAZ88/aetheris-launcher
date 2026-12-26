package modpack

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aetheris-launcher/internal/downloader"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockModrinth(t *testing.T, handler func(path string) (int, string)) {
	t.Helper()
	prev := downloader.Client
	t.Cleanup(func() { downloader.Client = prev })
	downloader.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		status, body := handler(r.URL.Path)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func modMetadata(id, dep string) string {
	return fmt.Sprintf(`[{"project_id":%q,"version_type":"release","version_number":"1",
		"files":[{"filename":"ignored.txt"},{"filename":"%s.jar","primary":true,
		"url":"https://example.invalid/%s.jar","hashes":{"sha1":"%x"}}],
		"dependencies":[{"project_id":%q,"dependency_type":"required"}]}]`,
		id, id, id, sha1.Sum([]byte(id)), dep)
}

func TestSyncModpackDeduplicatesAndReusesDownloads(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	counts := make(map[string]int)
	mockModrinth(t, func(path string) (int, string) {
		mu.Lock()
		defer mu.Unlock()
		counts[path]++
		switch path {
		case "/v2/project/fabric-api/version":
			return 200, modMetadata("api", "common")
		case "/v2/project/sodium/version":
			return 200, modMetadata("sodium-id", "common")
		case "/v2/project/common/version":
			return 200, modMetadata("common", "api")
		case "/v2/project/iris/version":
			return 200, "[]"
		case "/api.jar", "/sodium-id.jar", "/common.jar":
			return 200, strings.TrimSuffix(path[1:], ".jar")
		}
		t.Errorf("unexpected request %q", path)
		return 404, ""
	})
	for range 2 {
		saved, err := SyncModpackTarget(t.Context(), dir, []string{"iris", "sodium"}, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.Files) != 3 || saved.Files[0].ProjectID != "api" || saved.Files[2].ProjectID != "common" {
			t.Fatalf("unexpected manifest: %+v", saved.Files)
		}
	}
	if len(counts) != 7 {
		t.Fatalf("unexpected requests: %v", counts)
	}
	for path, count := range counts {
		if count != 1 {
			t.Errorf("%s requested %d times", path, count)
		}
	}
}

func TestFailedSyncKeepsInstalledFiles(t *testing.T) {
	for _, failure := range []string{"metadata", "checksum", "required"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			mods := filepath.Join(dir, "mods")
			if err := os.Mkdir(mods, 0755); err != nil {
				t.Fatal(err)
			}
			old := SavedManifest{MCVersion: TargetMCVersion, Loader: TargetLoader,
				Files: []TrackedModFile{{Filename: "old.jar"}}}
			raw, _ := json.Marshal(old)
			if err := os.WriteFile(getManifestPath(dir), raw, 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(mods, "old.jar"), []byte("old"), 0644); err != nil {
				t.Fatal(err)
			}

			mockModrinth(t, func(path string) (int, string) {
				switch path {
				case "/v2/project/fabric-api/version":
					return 200, modMetadata("api", "")
				case "/v2/project/sodium/version":
					switch failure {
					case "metadata":
						return 503, ""
					case "required":
						return 200, "[]"
					}
					return 200, modMetadata("sodium", "")
				case "/api.jar":
					return 200, "api"
				case "/sodium.jar":
					return 200, "bad checksum"
				}
				return 404, ""
			})
			if _, err := SyncModpackTarget(t.Context(), dir, []string{}, true, nil, nil); err == nil {
				t.Fatal("broken modpack was accepted")
			}
			entries, err := os.ReadDir(mods)
			if err != nil || len(entries) != 1 || entries[0].Name() != "old.jar" {
				t.Fatalf("unexpected files after failed sync: %v (%v)", entries, err)
			}
			if got, err := os.ReadFile(getManifestPath(dir)); err != nil || string(got) != string(raw) {
				t.Fatal("manifest replaced after failed sync")
			}
		})
	}
}

func TestQuarantineIncompatibleJars(t *testing.T) {
	dir := t.TempDir()
	mods := filepath.Join(dir, "mods")
	if err := os.Mkdir(mods, 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{
		"keep-mod-1.26.2+mc26.3.jar",
		"keep-regular-26.3.jar",
		"old-mod-26.2.jar",
		"old-mc26.2-fabric.jar",
		"xaeros-minimap-26.3.jar",
		"vulkancompat-1.0.jar",
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(mods, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	quarantineIncompatibleJars(mods, nil)
	for _, keep := range []string{"keep-mod-1.26.2+mc26.3.jar", "keep-regular-26.3.jar"} {
		if _, err := os.Stat(filepath.Join(mods, keep)); err != nil {
			t.Errorf("valid mod %q was wrongly quarantined", keep)
		}
	}
	for _, moved := range []string{"old-mod-26.2.jar", "old-mc26.2-fabric.jar", "xaeros-minimap-26.3.jar", "vulkancompat-1.0.jar"} {
		if _, err := os.Stat(filepath.Join(dir, "mods-incompatible-backup", moved)); err != nil {
			t.Errorf("incompatible mod %q was not quarantined", moved)
		}
	}
}
