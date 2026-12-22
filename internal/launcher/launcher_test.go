package launcher

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"aetheris-launcher/internal/platform"
)

func TestIsRuleAllowedAndMavenPath(t *testing.T) {
	curOS := platform.MojangOSName()
	rules := []Rule{
		{Action: "allow", OS: &struct {
			Name string `json:"name"`
			Arch string `json:"arch"`
		}{Name: curOS}},
	}
	if !IsRuleAllowed(rules, nil) {
		t.Fatalf("expected allow for current OS %s", curOS)
	}

	otherOS := "windows"
	if curOS == "windows" {
		otherOS = "linux"
	}
	otherRules := []Rule{
		{Action: "allow", OS: &struct {
			Name string `json:"name"`
			Arch string `json:"arch"`
		}{Name: otherOS}},
	}
	if IsRuleAllowed(otherRules, nil) {
		t.Fatalf("expected disallow for OS %s", otherOS)
	}

	featRules := []Rule{
		{Action: "allow", Features: map[string]bool{"is_quick_play_multiplayer": true}},
	}
	if IsRuleAllowed(featRules, map[string]bool{"is_quick_play_multiplayer": false}) {
		t.Fatal("expected feature gate false to disallow")
	}
	if !IsRuleAllowed(featRules, map[string]bool{"is_quick_play_multiplayer": true}) {
		t.Fatal("expected feature gate true to allow")
	}

	gotPath := MavenCoordinateToRelPath("org.lwjgl:lwjgl:3.4.3:natives-linux")
	wantPath := "org/lwjgl/lwjgl/3.4.3/lwjgl-3.4.3-natives-linux.jar"
	if gotPath != wantPath {
		t.Fatalf("got %q, want %q", gotPath, wantPath)
	}
}

func TestResolveVersionProfileAndExpandArgs(t *testing.T) {
	gameDir := t.TempDir()
	parentDir := filepath.Join(gameDir, "versions", "26.3")
	childDir := filepath.Join(gameDir, "versions", "fabric-loader-0.20.1-26.3")
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}

	parentJSON := map[string]any{
		"id":        "26.3",
		"type":      "release",
		"mainClass": "net.minecraft.client.main.Main",
		"libraries": []any{
			map[string]any{"name": "org.ow2.asm:asm:9.0"},
			map[string]any{"name": "com.google.code.gson:gson:2.14.0"},
		},
		"arguments": map[string]any{
			"game": []any{
				"--username", "${auth_player_name}",
				map[string]any{
					"rules": []any{
						map[string]any{
							"action":   "allow",
							"features": map[string]any{"is_quick_play_multiplayer": true},
						},
					},
					"value": []string{"--quickPlayMultiplayer", "${quickPlayMultiplayer}"},
				},
			},
			"jvm": []any{"-Djava.library.path=${natives_directory}"},
		},
	}
	childJSON := map[string]any{
		"id":           "fabric-loader-0.20.1-26.3",
		"inheritsFrom": "26.3",
		"mainClass":    "net.fabricmc.loader.impl.launch.knot.KnotClient",
		"libraries": []any{
			map[string]any{"name": "org.ow2.asm:asm:9.10.1"},
		},
	}

	pRaw, _ := json.Marshal(parentJSON)
	cRaw, _ := json.Marshal(childJSON)
	_ = os.WriteFile(filepath.Join(parentDir, "26.3.json"), pRaw, 0o644)
	_ = os.WriteFile(filepath.Join(childDir, "fabric-loader-0.20.1-26.3.json"), cRaw, 0o644)

	resolved, err := ResolveVersionProfile(context.Background(), gameDir, "fabric-loader-0.20.1-26.3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.MainClass != "net.fabricmc.loader.impl.launch.knot.KnotClient" {
		t.Fatalf("unexpected mainClass: %s", resolved.MainClass)
	}
	if len(resolved.Libraries) != 2 {
		t.Fatalf("expected child asm to override parent asm (2 libs total), got %d", len(resolved.Libraries))
	}
	if resolved.Libraries[0].Name != "org.ow2.asm:asm:9.10.1" {
		t.Fatalf("expected child asm 9.10.1 first, got %s", resolved.Libraries[0].Name)
	}

	expanded := expandArgumentList(
		resolved.Arguments.Game,
		map[string]string{
			"auth_player_name":     "Tester",
			"quickPlayMultiplayer": "159.194.243.222",
		},
		map[string]bool{"is_quick_play_multiplayer": true},
	)
	if !slices.Equal(expanded, []string{"--username", "Tester", "--quickPlayMultiplayer", "159.194.243.222"}) {
		t.Fatalf("unexpected expanded game args: %v", expanded)
	}
}
