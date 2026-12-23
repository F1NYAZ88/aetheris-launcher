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
