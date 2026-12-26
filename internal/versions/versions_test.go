package versions

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureTargetFabricInstalledNumericSort(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"fabric-loader-0.9.0-26.3", "fabric-loader-0.16.10-26.3", "fabric-loader-0.16.2-26.3"} {
		vDir := filepath.Join(dir, "versions", id)
		if err := os.MkdirAll(vDir, 0o755); err != nil {
			t.Fatal(err)
		}
		data := `{"id":"` + id + `","inheritsFrom":"26.3","mainClass":"net.fabricmc.loader.impl.launch.knot.KnotClient"}`
		if err := os.WriteFile(filepath.Join(vDir, id+".json"), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := EnsureTargetFabricInstalled(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "fabric-loader-0.16.10-26.3" {
		t.Fatalf("expected newest numeric loader, got %q", got)
	}
}
