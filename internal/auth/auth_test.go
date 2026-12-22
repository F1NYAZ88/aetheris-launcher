package auth

import (
	"regexp"
	"testing"
)

func TestGenerateOfflineUUIDAndCreateAccount(t *testing.T) {
	uuid := GenerateOfflineUUID("F1NYAZ88")
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-3[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if !uuidRe.MatchString(uuid) {
		t.Fatalf("invalid UUIDv3 format: %s", uuid)
	}
	if uuid != GenerateOfflineUUID("F1NYAZ88") {
		t.Fatal("expected deterministic offline UUID")
	}

	acc, err := CreateOfflineAccount("  Player_01 ")
	if err != nil {
		t.Fatalf("expected valid account, got %v", err)
	}
	if acc.ID != "offline:player_01" || acc.Username != "Player_01" || acc.Type != "offline" {
		t.Fatalf("unexpected account: %+v", acc)
	}

	for _, bad := range []string{"", "ab", "too_long_nickname_here", "bad nick!"} {
		if _, err := CreateOfflineAccount(bad); err == nil {
			t.Fatalf("expected error for invalid nick %q", bad)
		}
	}
}
