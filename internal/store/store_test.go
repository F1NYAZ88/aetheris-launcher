package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestStoreMigrationsAndUpdates(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	t.Setenv("HOME", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("LOCALAPPDATA", tmpHome)

	cfgDir := filepath.Join(tmpHome, "aetheris-launcher")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{
  "theme": "zxc",
  "uiRevision": "zxc-v1",
  "modpackRevision": "old",
  "enabledMods": ["sodium", "xaeros-minimap"],
  "selectedAccountId": "ms:123",
  "accounts": [{"id": "ms:123", "type": "microsoft", "username": "OldMS", "uuid": "123"}],
  "snowEnabled": false
}`
	if err := os.WriteFile(filepath.Join(cfgDir, "launcher-config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := New()
	if err != nil {
		t.Fatal(err)
	}
	pub := s.GetPublicSettings()
	if pub.Theme != "dark" {
		t.Fatalf("expected legacy zxc theme migrated to dark, got %q", pub.Theme)
	}
	if slices.Contains(pub.EnabledMods, "xaeros-minimap") {
		t.Fatalf("expected xaeros-minimap removed in migration: %v", pub.EnabledMods)
	}
	if len(pub.Accounts) != 0 || pub.SelectedAccountId != nil {
		t.Fatalf("expected legacy microsoft accounts removed: %+v", pub.Accounts)
	}

	updated := s.UpdateSettings(map[string]any{"snowEnabled": true, "theme": "light"})
	if !updated.SnowEnabled || updated.Theme != "light" {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	acc := Account{ID: "offline:alex", Type: "offline", Username: "Alex", UUID: "1111"}
	if _, err := s.SaveAccount(acc, true); err != nil {
		t.Fatal(err)
	}
	if sel := s.GetPublicSettings().SelectedAccountId; sel == nil || *sel != "offline:alex" {
		t.Fatalf("expected account auto-selected, got %v", sel)
	}
	afterDel, err := s.RemoveAccount("offline:alex")
	if err != nil {
		t.Fatal(err)
	}
	if len(afterDel.Accounts) != 0 || afterDel.SelectedAccountId != nil {
		t.Fatalf("expected empty accounts after removal: %+v", afterDel)
	}
}

func TestWindowAndSnowMigration(t *testing.T) {
	for _, tc := range []struct{ json, action, snow string }{
		{`{"closeLauncherOnStart":true,"snowEnabled":true}`, "minimize", "light"},
		{`{"closeLauncherOnStart":false,"snowEnabled":false}`, "stay", "off"},
		{`{"afterLaunchAction":"close","snowMode":"blizzard","snowEnabled":false}`, "close", "blizzard"},
	} {
		dir := t.TempDir()
		s := &Store{configDir: dir, configPath: filepath.Join(dir, "launcher-config.json")}
		if err := os.WriteFile(s.configPath, []byte(tc.json), 0600); err != nil {
			t.Fatal(err)
		}
		s.load()
		if c := s.GetPublicSettings(); c.AfterLaunchAction != tc.action || c.SnowMode != tc.snow {
			t.Fatal(c)
		}
		s.UpdateSettings(map[string]any{"afterLaunchAction": "tray", "snowMode": "blizzard"})
		s.load()
		if c := s.GetPublicSettings(); c.AfterLaunchAction != "tray" || c.SnowMode != "blizzard" {
			t.Fatal(c)
		}
	}
}

func TestUpdateSettingsValidation(t *testing.T) {
	dir := t.TempDir()
	s := &Store{configDir: dir, configPath: filepath.Join(dir, "launcher-config.json"), cfg: defaultConfig(dir)}
	prevDir := s.cfg.GameDir
	pub := s.UpdateSettings(map[string]any{
		"gameDir":           "   ",
		"ramMinMb":          float64(6144),
		"ramMaxMb":          float64(2048),
		"windowWidth":       float64(10),
		"windowHeight":      float64(99999),
		"selectedAccountId": "nonexistent",
		"enabledMods":       []any{"sodium", "sodium", "unknown-mod"},
	})
	if pub.GameDir != prevDir {
		t.Fatalf("blank gameDir should be ignored, got %q", pub.GameDir)
	}
	if pub.RamMinMb > pub.RamMaxMb {
		t.Fatalf("ramMinMb (%d) > ramMaxMb (%d)", pub.RamMinMb, pub.RamMaxMb)
	}
	if pub.WindowWidth != 320 || pub.WindowHeight != 4320 {
		t.Fatalf("unexpected clamped window size: %dx%d", pub.WindowWidth, pub.WindowHeight)
	}
	if pub.SelectedAccountId != nil {
		t.Fatalf("nonexistent account should be rejected, got %v", *pub.SelectedAccountId)
	}
	if !slices.Equal(pub.EnabledMods, []string{"sodium"}) {
		t.Fatalf("unexpected filtered enabledMods: %v", pub.EnabledMods)
	}
}
