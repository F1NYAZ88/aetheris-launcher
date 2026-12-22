package auth

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"aetheris-launcher/internal/store"
)

var validNickRe = regexp.MustCompile(`^[a-zA-Z0-9_]{3,16}$`)

// GenerateOfflineUUID produces the standard Minecraft OfflinePlayer UUIDv3.
func GenerateOfflineUUID(username string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + username))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	h := hex.EncodeToString(sum[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:])
}

// CreateOfflineAccount validates username and builds an offline account record.
func CreateOfflineAccount(username string) (store.Account, error) {
	clean := strings.TrimSpace(username)
	if !validNickRe.MatchString(clean) {
		return store.Account{}, errors.New("никнейм должен содержать 3–16 символов (латинские буквы, цифры и _)")
	}
	uuid := GenerateOfflineUUID(clean)
	return store.Account{
		ID:       "offline:" + strings.ToLower(clean),
		Type:     "offline",
		Username: clean,
		UUID:     uuid,
	}, nil
}
