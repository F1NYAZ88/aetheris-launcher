package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonResponse(status int, body any) *http.Response {
	raw, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(raw)),
	}
}

func TestYggdrasilLoginRefreshLogout(t *testing.T) {
	uuid := GenerateOfflineUUID("F1NYAZ88")
	profileID := strings.ReplaceAll(uuid, "-", "")

	var seenActions []string
	y := NewYggdrasil()
	y.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "wergb.ru" {
			t.Fatalf("unexpected target URL: %s", req.URL)
		}
		action := strings.TrimPrefix(req.URL.Path, "/auth/")
		seenActions = append(seenActions, action)
		switch action {
		case "authenticate":
			return jsonResponse(http.StatusOK, map[string]any{
				"accessToken":     "tok-1",
				"clientToken":     "cli-1",
				"selectedProfile": map[string]any{"id": profileID, "name": "F1NYAZ88"},
			}), nil
		case "refresh":
			var body Tokens
			_ = json.NewDecoder(req.Body).Decode(&body)
			if body.Access != "tok-1" || body.Client != "cli-1" {
				t.Fatalf("unexpected refresh tokens: %+v", body)
			}
			return jsonResponse(http.StatusOK, map[string]any{
				"accessToken":     "tok-2",
				"clientToken":     "cli-1",
				"selectedProfile": map[string]any{"id": profileID, "name": "F1NYAZ88"},
			}), nil
		case "invalidate":
			var body Tokens
			_ = json.NewDecoder(req.Body).Decode(&body)
			if body.Access != "tok-2" || body.Client != "cli-1" {
				t.Fatalf("unexpected invalidate tokens: %+v", body)
			}
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		default:
			t.Fatalf("unexpected action: %s", action)
			return nil, nil
		}
	})

	acc, err := y.Login(context.Background(), "F1NYAZ88", "super-secret-password")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if acc.Type != "drasl" || acc.Username != "F1NYAZ88" || acc.UUID != uuid || acc.ID != "drasl:"+profileID {
		t.Fatalf("unexpected account: %+v", acc)
	}
	if strings.Contains(acc.Session, "super-secret-password") {
		t.Fatal("password must never be stored in session")
	}

	next, token, err := y.Refresh(context.Background(), acc)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	if token != "tok-2" || next.UUID != uuid {
		t.Fatalf("unexpected refresh result: token=%q acc=%+v", token, next)
	}

	if err := y.Logout(context.Background(), next); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}

	if strings.Join(seenActions, ",") != "authenticate,refresh,invalidate" {
		t.Fatalf("unexpected actions: %v", seenActions)
	}
}

func TestYggdrasilRejectsBadUUIDAndUnauthorized(t *testing.T) {
	y := NewYggdrasil()
	y.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, map[string]any{
			"accessToken":     "tok-1",
			"clientToken":     "cli-1",
			"selectedProfile": map[string]any{"id": "00000000000000000000000000000000", "name": "F1NYAZ88"},
		}), nil
	})
	if _, err := y.Login(context.Background(), "F1NYAZ88", "password123456"); err == nil {
		t.Fatal("expected error for mismatched offline UUID")
	}

	y.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusUnauthorized, map[string]any{"errorMessage": "echo secret"}), nil
	})
	_, err := y.Login(context.Background(), "F1NYAZ88", "password123456")
	if err == nil || strings.Contains(err.Error(), "echo secret") {
		t.Fatalf("expected sanitized auth error, got %v", err)
	}

	raw, _ := json.Marshal(Tokens{Access: "tok", Client: "cli"})
	expired := store.Account{ID: "drasl:1", Type: "drasl", Username: "F1NYAZ88", UUID: GenerateOfflineUUID("F1NYAZ88"), Session: platform.ProtectSecret(string(raw))}
	if _, _, err := y.Refresh(context.Background(), expired); err != ErrExpired {
		t.Fatalf("expected ErrExpired, got %v", err)
	}
}

func TestEnsureAgentVerifiesDigestAndCaches(t *testing.T) {
	payload := []byte("fake-injector-jar-content")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	calls := 0
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		}),
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "authlib-injector.jar")
	if err := ensureAgent(context.Background(), client, path, digest); err != nil {
		t.Fatalf("ensureAgent download failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 download call, got %d", calls)
	}
	if err := ensureAgent(context.Background(), client, path, digest); err != nil {
		t.Fatalf("ensureAgent cached check failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected cached file to avoid re-download, got %d calls", calls)
	}

	badPath := filepath.Join(dir, "bad.jar")
	if err := ensureAgent(context.Background(), client, badPath, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}
	if _, err := os.Stat(badPath); !os.IsNotExist(err) {
		t.Fatalf("bad download must not be moved to destination, stat err=%v", err)
	}
}
