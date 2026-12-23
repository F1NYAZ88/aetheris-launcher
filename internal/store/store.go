package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"aetheris-launcher/internal/modpack"
	"aetheris-launcher/internal/platform"
)

// Account holds a private Offline or Drasl profile.
type Account struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Username string `json:"username"`
	UUID     string `json:"uuid"`
	Session  string `json:"session,omitempty"` // protected Yggdrasil tokens, never sent to the renderer
}

// PublicAccount omits internal credentials when sent to the renderer UI.
type PublicAccount struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Username string `json:"username"`
	UUID     string `json:"uuid"`
}

// Config is the persisted launcher configuration JSON.
type Config struct {
	GameDir              string    `json:"gameDir"`
	RamMinMb             int       `json:"ramMinMb"`
	RamMaxMb             int       `json:"ramMaxMb"`
	JavaPath             string    `json:"javaPath"`
	JvmArgs              string    `json:"jvmArgs"`
	WindowWidth          int       `json:"windowWidth"`
	WindowHeight         int       `json:"windowHeight"`
	AfterLaunchAction    string    `json:"afterLaunchAction"`
	CloseLauncherOnStart bool      `json:"closeLauncherOnStart"`
	ShowSnapshots        bool      `json:"showSnapshots"`
	SelectedVersion      string    `json:"selectedVersion"`
	SelectedAccountId    *string   `json:"selectedAccountId"`
	Accounts             []Account `json:"accounts"`
	EnabledMods          []string  `json:"enabledMods"`
	ModpackRevision      string    `json:"modpackRevision"`
	UIRevision           string    `json:"uiRevision"`
	Theme                string    `json:"theme"`
	SnowMode             string    `json:"snowMode"`
	SnowEnabled          bool      `json:"snowEnabled"`
	SidebarCollapsed     bool      `json:"sidebarCollapsed"`
}

// PublicConfig is safe for returning to the UI layer.
type PublicConfig struct {
	GameDir              string          `json:"gameDir"`
	RamMinMb             int             `json:"ramMinMb"`
	RamMaxMb             int             `json:"ramMaxMb"`
	JavaPath             string          `json:"javaPath"`
	JvmArgs              string          `json:"jvmArgs"`
	WindowWidth          int             `json:"windowWidth"`
	WindowHeight         int             `json:"windowHeight"`
	AfterLaunchAction    string          `json:"afterLaunchAction"`
	CloseLauncherOnStart bool            `json:"closeLauncherOnStart"`
	ShowSnapshots        bool            `json:"showSnapshots"`
	SelectedVersion      string          `json:"selectedVersion"`
	SelectedAccountId    *string         `json:"selectedAccountId"`
	Accounts             []PublicAccount `json:"accounts"`
	EnabledMods          []string        `json:"enabledMods"`
	ModpackRevision      string          `json:"modpackRevision"`
	UIRevision           string          `json:"uiRevision"`
	Theme                string          `json:"theme"`
	SnowMode             string          `json:"snowMode"`
	SnowEnabled          bool            `json:"snowEnabled"`
	SidebarCollapsed     bool            `json:"sidebarCollapsed"`
}

// Store provides thread-safe JSON config persistence.
type Store struct {
	mu         sync.RWMutex
	configDir  string
	configPath string
	cfg        Config
}

func defaultConfig(baseDir string) Config {
	return Config{
		GameDir:              filepath.Join(baseDir, "minecraft"),
		RamMinMb:             1024,
		RamMaxMb:             4096,
		JavaPath:             "",
		JvmArgs:              "-XX:+UseG1GC -XX:+ParallelRefProcEnabled -XX:MaxGCPauseMillis=200 -XX:+UnlockExperimentalVMOptions",
		WindowWidth:          854,
		WindowHeight:         480,
		AfterLaunchAction:    "stay",
		CloseLauncherOnStart: false,
		ShowSnapshots:        false,
		SelectedVersion:      "",
		SelectedAccountId:    nil,
		Accounts:             []Account{},
		EnabledMods:          modpack.DefaultEnabledModSlugs(),
		ModpackRevision:      "26.3-qol-v2",
		UIRevision:           "aetheris-clean-v2",
		Theme:                "dark",
		SnowMode:             "off",
		SnowEnabled:          false,
		SidebarCollapsed:     false,
	}
}

// New creates and loads a ConfigStore rooted at platform.ConfigDir().
func New() (*Store, error) {
	dir, err := platform.ConfigDir()
	if err != nil {
		return nil, err
	}
	s := &Store{
		configDir:  dir,
		configPath: filepath.Join(dir, "launcher-config.json"),
		cfg:        defaultConfig(dir),
	}
	s.load()
	return s, nil
}

func (s *Store) load() {
	s.mu.Lock()
	defer s.mu.Unlock()

	defaults := defaultConfig(s.configDir)
	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		s.cfg = defaults
		_ = s.saveLocked()
		return
	}

	parsed := defaults
	parsed.SnowMode = ""
	parsed.AfterLaunchAction = ""
	if err := json.Unmarshal(raw, &parsed); err != nil {
		s.cfg = defaults
		return
	}

	dirty := false
	switch parsed.SnowMode {
	case "off", "light", "blizzard":
	default:
		parsed.SnowMode = "off"
		if parsed.SnowEnabled {
			parsed.SnowMode = "light"
		}
		dirty = true
	}
	parsed.SnowEnabled = parsed.SnowMode != "off"
	switch parsed.AfterLaunchAction {
	case "stay", "minimize", "tray", "close":
	default:
		parsed.AfterLaunchAction = "stay"
		if parsed.CloseLauncherOnStart {
			parsed.AfterLaunchAction = "minimize"
		}
		dirty = true
	}
	parsed.CloseLauncherOnStart = parsed.AfterLaunchAction != "stay"
	supportedAccounts := make([]Account, 0, len(parsed.Accounts))
	for _, acc := range parsed.Accounts {
		if acc.Type == "microsoft" {
			dirty = true
			continue
		}
		supportedAccounts = append(supportedAccounts, acc)
	}
	if len(supportedAccounts) != len(parsed.Accounts) {
		parsed.Accounts = supportedAccounts
		if parsed.SelectedAccountId != nil {
			stillExists := false
			for _, acc := range supportedAccounts {
				if acc.ID == *parsed.SelectedAccountId {
					stillExists = true
					break
				}
			}
			if !stillExists {
				if len(supportedAccounts) > 0 {
					id := supportedAccounts[0].ID
					parsed.SelectedAccountId = &id
				} else {
					parsed.SelectedAccountId = nil
				}
			}
		}
	}
	if parsed.ModpackRevision != defaults.ModpackRevision {
		seen := make(map[string]bool)
		var merged []string
		for _, slug := range parsed.EnabledMods {
			if slug == "xaeros-minimap" || seen[slug] {
				continue
			}
			seen[slug] = true
			merged = append(merged, slug)
		}
		for _, slug := range modpack.DefaultEnabledModSlugs() {
			if !seen[slug] {
				seen[slug] = true
				merged = append(merged, slug)
			}
		}
		parsed.EnabledMods = merged
		parsed.ModpackRevision = defaults.ModpackRevision
		dirty = true
	}

	if parsed.UIRevision != defaults.UIRevision || parsed.Theme == "zxc" {
		parsed.Theme = "dark"
		parsed.UIRevision = defaults.UIRevision
		dirty = true
	}
	if parsed.Theme != "light" {
		parsed.Theme = "dark"
	}

	s.cfg = parsed
	if dirty {
		_ = s.saveLocked()
	}
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := s.configPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.configPath)
}

// GetAll returns a copy of the full config. Session fields remain protected.
func (s *Store) GetAll() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.cfg
	out.Accounts = append([]Account(nil), s.cfg.Accounts...)
	out.EnabledMods = append([]string(nil), s.cfg.EnabledMods...)
	return out
}

// GetPublicSettings returns settings stripped of secret tokens.
func (s *Store) GetPublicSettings() PublicConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.toPublicLocked()
}

func (s *Store) toPublicLocked() PublicConfig {
	pubAccounts := make([]PublicAccount, len(s.cfg.Accounts))
	for i, acc := range s.cfg.Accounts {
		pubAccounts[i] = PublicAccount{
			ID:       acc.ID,
			Type:     acc.Type,
			Username: acc.Username,
			UUID:     acc.UUID,
		}
	}
	return PublicConfig{
		GameDir:              s.cfg.GameDir,
		RamMinMb:             s.cfg.RamMinMb,
		RamMaxMb:             s.cfg.RamMaxMb,
		JavaPath:             s.cfg.JavaPath,
		JvmArgs:              s.cfg.JvmArgs,
		WindowWidth:          s.cfg.WindowWidth,
		WindowHeight:         s.cfg.WindowHeight,
		AfterLaunchAction:    s.cfg.AfterLaunchAction,
		CloseLauncherOnStart: s.cfg.CloseLauncherOnStart,
		ShowSnapshots:        s.cfg.ShowSnapshots,
		SelectedVersion:      s.cfg.SelectedVersion,
		SelectedAccountId:    s.cfg.SelectedAccountId,
		Accounts:             pubAccounts,
		EnabledMods:          append([]string(nil), s.cfg.EnabledMods...),
		ModpackRevision:      s.cfg.ModpackRevision,
		UIRevision:           s.cfg.UIRevision,
		Theme:                s.cfg.Theme,
		SnowMode:             s.cfg.SnowMode,
		SnowEnabled:          s.cfg.SnowEnabled,
		SidebarCollapsed:     s.cfg.SidebarCollapsed,
	}
}

// UpdateSettings applies allowed partial updates from JSON map and saves to disk.
func (s *Store) UpdateSettings(partial map[string]any) PublicConfig {
	s.mu.Lock()
	defer s.mu.Unlock()

	if v, ok := partial["gameDir"].(string); ok && v != "" {
		s.cfg.GameDir = v
	}
	if v, ok := asInt(partial["ramMinMb"]); ok && v > 0 {
		s.cfg.RamMinMb = v
	}
	if v, ok := asInt(partial["ramMaxMb"]); ok && v > 0 {
		s.cfg.RamMaxMb = v
	}
	if v, ok := partial["javaPath"].(string); ok {
		s.cfg.JavaPath = v
	}
	if v, ok := partial["jvmArgs"].(string); ok {
		s.cfg.JvmArgs = v
	}
	if v, ok := asInt(partial["windowWidth"]); ok && v > 0 {
		s.cfg.WindowWidth = v
	}
	if v, ok := asInt(partial["windowHeight"]); ok && v > 0 {
		s.cfg.WindowHeight = v
	}
	if v, ok := partial["afterLaunchAction"].(string); ok {
		switch v {
		case "stay", "minimize", "tray", "close":
			s.cfg.AfterLaunchAction = v
			s.cfg.CloseLauncherOnStart = v != "stay"
		}
	} else if v, ok := partial["closeLauncherOnStart"].(bool); ok {
		s.cfg.AfterLaunchAction = "stay"
		if v {
			s.cfg.AfterLaunchAction = "minimize"
		}
		s.cfg.CloseLauncherOnStart = v
	}
	if v, ok := partial["showSnapshots"].(bool); ok {
		s.cfg.ShowSnapshots = v
	}
	if v, ok := partial["selectedVersion"].(string); ok {
		s.cfg.SelectedVersion = v
	}
	if rawSel, exists := partial["selectedAccountId"]; exists {
		if rawSel == nil {
			s.cfg.SelectedAccountId = nil
		} else if str, ok := rawSel.(string); ok {
			s.cfg.SelectedAccountId = &str
		}
	}
	if rawMods, ok := partial["enabledMods"].([]any); ok {
		slugs := make([]string, 0, len(rawMods))
		for _, item := range rawMods {
			if str, ok := item.(string); ok {
				slugs = append(slugs, str)
			}
		}
		s.cfg.EnabledMods = slugs
	} else if slugs, ok := partial["enabledMods"].([]string); ok {
		s.cfg.EnabledMods = append([]string(nil), slugs...)
	}
	if v, ok := partial["theme"].(string); ok {
		if v == "light" {
			s.cfg.Theme = "light"
		} else {
			s.cfg.Theme = "dark"
		}
	}
	if v, ok := partial["snowMode"].(string); ok {
		switch v {
		case "off", "light", "blizzard":
			s.cfg.SnowMode = v
			s.cfg.SnowEnabled = v != "off"
		}
	} else if v, ok := partial["snowEnabled"].(bool); ok {
		s.cfg.SnowMode = "off"
		if v {
			s.cfg.SnowMode = "light"
		}
		s.cfg.SnowEnabled = v
	}
	if v, ok := partial["sidebarCollapsed"].(bool); ok {
		s.cfg.SidebarCollapsed = v
	}

	_ = s.saveLocked()
	return s.toPublicLocked()
}

// GetAccountByID returns only the requested account. Never silently fall back to Offline.
func (s *Store) GetAccountByID(id *string) *Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if id != nil {
		for _, acc := range s.cfg.Accounts {
			if acc.ID == *id {
				c := acc
				return &c
			}
		}
	}
	return nil
}

// SaveAccount persists a newly authenticated profile or a rotated session.
func (s *Store) SaveAccount(account Account, selectNow bool) (PublicConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.cfg
	s.cfg.Accounts = append([]Account(nil), prev.Accounts...)
	idx := -1
	for i, existing := range s.cfg.Accounts {
		if existing.ID == account.ID {
			idx = i
			break
		}
	}
	if idx >= 0 {
		s.cfg.Accounts[idx] = account
	} else {
		s.cfg.Accounts = append(s.cfg.Accounts, account)
	}
	if selectNow || s.cfg.SelectedAccountId == nil || *s.cfg.SelectedAccountId == "" {
		id := account.ID
		s.cfg.SelectedAccountId = &id
	}
	return s.commitAccountsLocked(prev)
}

func (s *Store) commitAccountsLocked(prev Config) (PublicConfig, error) {
	if err := s.saveLocked(); err != nil {
		s.cfg = prev
		return PublicConfig{}, err
	}
	return s.toPublicLocked(), nil
}

// RemoveAccount deletes an account by ID and reassigns SelectedAccountId if needed.
func (s *Store) RemoveAccount(id string) (PublicConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.cfg
	filtered := make([]Account, 0, len(s.cfg.Accounts))
	for _, acc := range s.cfg.Accounts {
		if acc.ID != id {
			filtered = append(filtered, acc)
		}
	}
	s.cfg.Accounts = filtered
	if s.cfg.SelectedAccountId != nil && *s.cfg.SelectedAccountId == id {
		if len(filtered) > 0 {
			next := filtered[0].ID
			s.cfg.SelectedAccountId = &next
		} else {
			s.cfg.SelectedAccountId = nil
		}
	}
	return s.commitAccountsLocked(prev)
}

func asInt(val any) (int, bool) {
	switch v := val.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	default:
		return 0, false
	}
}
