package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"aetheris-launcher/internal/buildinfo"
	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/store"
)

const DraslURL = "https://wergb.ru"

var (
	ErrExpired    = errors.New("сессия Aetheris истекла, войдите снова")
	errBadProfile = errors.New("профиль Drasl не совпадает с игровым ником или его Offline UUID")
)

// Both values are required by Drasl for refresh and invalidate. Never return
// this type or a private store.Account to the webview.
type Tokens struct {
	Access string `json:"accessToken"`
	Client string `json:"clientToken"`
}

type authResponse struct {
	Tokens
	Profile struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"selectedProfile"`
}

type Yggdrasil struct {
	http *http.Client
}

func NewYggdrasil() *Yggdrasil {
	return &Yggdrasil{http: &http.Client{
		Timeout: 15 * time.Second,
		// In particular, never repeat a credential-bearing POST on a 307/308.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (y *Yggdrasil) post(ctx context.Context, action string, body any) (authResponse, error) {
	var result authResponse
	raw, err := json.Marshal(body)
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, DraslURL+"/auth/"+action, bytes.NewReader(raw))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", buildinfo.UserAgent)
	resp, err := y.http.Do(req)
	if err != nil {
		return result, errors.New("не удалось подключиться к wergb.ru по HTTPS")
	}
	defer resp.Body.Close()
	// Server error pages may echo sensitive input. Use local messages only.
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		if action == "authenticate" {
			return result, errors.New("проверьте логин и пароль Aetheris")
		}
		return result, ErrExpired
	case http.StatusTooManyRequests:
		return result, errors.New("слишком много попыток, повторите позже")
	case http.StatusNoContent, http.StatusOK:
		if action == "invalidate" {
			return result, nil
		}
	default:
		return result, errors.New("сервис аккаунтов Aetheris недоступен")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result); err != nil ||
		result.Access == "" || result.Client == "" || strings.ContainsAny(result.Access, "\x00\r\n") {
		return authResponse{}, errors.New("неверный ответ сервиса аккаунтов")
	}
	return result, nil
}

func (r authResponse) account() (store.Account, error) {
	name := r.Profile.Name
	if !validNickRe.MatchString(name) {
		return store.Account{}, errors.New("войдите по игровому нику профиля Drasl")
	}
	uuid := GenerateOfflineUUID(name)
	id := strings.ReplaceAll(uuid, "-", "")
	if !strings.EqualFold(id, r.Profile.ID) {
		return store.Account{}, errBadProfile
	}
	raw, err := json.Marshal(r.Tokens)
	if err != nil {
		return store.Account{}, err
	}
	protected := platform.ProtectSecret(string(raw))
	if protected == "" {
		return store.Account{}, errors.New("не удалось защитить токен с помощью DPAPI")
	}
	return store.Account{ID: "drasl:" + id, Type: "drasl", Username: name, UUID: uuid, Session: protected}, nil
}

func (y *Yggdrasil) Login(ctx context.Context, login, password string) (store.Account, error) {
	login = strings.TrimSpace(login)
	if !validNickRe.MatchString(login) || password == "" {
		return store.Account{}, errors.New("введите игровой ник и пароль Aetheris")
	}
	// Omitting clientToken requests a new random identifier from Drasl.
	r, err := y.post(ctx, "authenticate", map[string]any{
		"username": login, "password": password, "agent": map[string]any{"name": "Minecraft", "version": 1},
	})
	if err != nil {
		return store.Account{}, err
	}
	return r.account()
}

func session(acc store.Account) (Tokens, error) {
	var t Tokens
	if acc.Type != "drasl" || json.Unmarshal([]byte(platform.UnprotectSecret(acc.Session)), &t) != nil ||
		t.Access == "" || t.Client == "" {
		return Tokens{}, ErrExpired
	}
	return t, nil
}

func (y *Yggdrasil) Refresh(ctx context.Context, acc store.Account) (store.Account, string, error) {
	t, err := session(acc)
	if err != nil {
		return store.Account{}, "", err
	}
	r, err := y.post(ctx, "refresh", t)
	if err != nil {
		return store.Account{}, "", err
	}
	next, err := r.account()
	if err != nil {
		return store.Account{}, "", err
	}
	if r.Client != t.Client || next.ID != acc.ID || next.UUID != acc.UUID || next.Username != acc.Username {
		return store.Account{}, "", errBadProfile
	}
	return next, r.Access, nil
}

func (y *Yggdrasil) Logout(ctx context.Context, acc store.Account) error {
	t, err := session(acc)
	if err != nil {
		return err
	}
	_, err = y.post(ctx, "invalidate", t)
	return err
}
