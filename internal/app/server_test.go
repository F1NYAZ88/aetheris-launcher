package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"aetheris-launcher/internal/store"
)

func TestHTTPBridgeSecurityRPCAndSSE(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpHome)
	t.Setenv("HOME", tmpHome)
	t.Setenv("APPDATA", tmpHome)
	t.Setenv("LOCALAPPDATA", tmpHome)

	st, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	var themedDark *bool
	application, err := NewApp(st, PlatformHooks{
		SetWindowTheme: func(dark bool) {
			themedDark = &dark
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	baseURL, stop, err := application.StartHTTP()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	// 1. Assets served cleanly & token injected into bridge.js
	resp, err := http.Get(baseURL)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET / failed: status=%v err=%v", resp, err)
	}
	indexBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(indexBody), "Aetheris") {
		t.Fatal("index.html missing Aetheris")
	}

	bResp, err := http.Get(baseURL + "bridge.js")
	if err != nil || bResp.StatusCode != 200 {
		t.Fatalf("GET /bridge.js failed: %v", err)
	}
	bridgeBody, _ := io.ReadAll(bResp.Body)
	bResp.Body.Close()
	if strings.Contains(string(bridgeBody), "__AETHERIS_TOKEN__") {
		t.Fatal("token placeholder was not substituted in bridge.js")
	}

	// 2. Unauthorized RPC rejected
	unauthResp, err := http.Post(baseURL+"api/rpc", "application/json", strings.NewReader(`{"method":"app:getState"}`))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthResp.StatusCode)
	}

	callRPC := func(method string, params any) map[string]any {
		raw, _ := json.Marshal(map[string]any{"method": method, "params": params})
		req, _ := http.NewRequest(http.MethodPost, baseURL+"api/rpc", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Aetheris-Token", application.token)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("RPC %s error: %v", method, err)
		}
		defer r.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("RPC %s decode error: %v", method, err)
		}
		if errMsg, ok := out["error"].(string); ok && errMsg != "" {
			t.Fatalf("RPC %s returned error: %s", method, errMsg)
		}
		resMap, _ := out["result"].(map[string]any)
		return resMap
	}

	// 3. app:getState returns default serverIp 159.194.243.222
	stRes := callRPC("app:getState", nil)
	if stRes["serverIp"] != "159.194.243.222" {
		t.Fatalf("unexpected serverIp: %v", stRes["serverIp"])
	}
	if _, ok := stRes["javaInstallations"]; ok {
		t.Fatal("startup should not scan Java installations")
	}
	if stRes["installedVersions"] == nil || stRes["modpack"] == nil {
		t.Fatal("missing installation summary")
	}

	// 4. Snow state & theme RPC persistence
	upd := callRPC("settings:update", map[string]any{"snowEnabled": true, "theme": "light"})
	if upd["snowEnabled"] != true || upd["theme"] != "light" {
		t.Fatalf("unexpected updated settings: %v", upd)
	}
	if themedDark == nil || *themedDark != false {
		t.Fatalf("expected SetWindowTheme(false) callback on light theme")
	}

	// 5. Offline login
	loginRes := callRPC("auth:loginOffline", "Tester99")
	if loginRes["selectedAccountId"] != "offline:tester99" {
		t.Fatalf("unexpected selectedAccountId: %v", loginRes["selectedAccountId"])
	}

	// 6. Server ping RPC against loopback mock
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Read(make([]byte, 256))
		msg := `{"version":{"name":"26.3"},"players":{"online":3,"max":12}}`
		// packet length = 1 (id) + 1 (varint strlen) + len(msg)
		pktLen := 1 + 1 + len(msg)
		buf := append([]byte{byte(pktLen), 0x00, byte(len(msg))}, []byte(msg)...)
		_, _ = c.Write(buf)
	}()
	pingRes := callRPC("server:ping", ln.Addr().String())
	if pingRes["online"] != true || pingRes["playersOnline"] != float64(3) {
		t.Fatalf("unexpected server:ping result: %v", pingRes)
	}

	// 7. SSE streaming
	sseResp, err := http.Get(baseURL + "api/events?token=" + application.token)
	if err != nil || sseResp.StatusCode != 200 {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseResp.Body.Close()

	application.Emit("launcher:log", "hello-sse")
	reader := bufio.NewReader(sseResp.Body)
	deadline := time.Now().Add(2 * time.Second)
	var gotEvent bool
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, `"hello-sse"`) {
			gotEvent = true
			break
		}
	}
	if !gotEvent {
		t.Fatal("did not receive emitted SSE event")
	}
}

func TestBusyInstallationRejectsConcurrentWrites(t *testing.T) {
	a := &App{}
	a.prepareMu.Lock()
	for _, method := range []string{"game:launch", "game:restart", "modpack:sync", "auth:loginDrasl"} {
		if _, err := a.dispatchRPC(t.Context(), method, nil); err == nil {
			a.prepareMu.Unlock()
			t.Fatalf("%s allowed during another installation", method)
		}
	}
	a.updateInstalled = true
	if _, err := a.dispatchRPC(t.Context(), "update:install", nil); err == nil || err.Error() != "обновление уже подготовлено" {
		a.prepareMu.Unlock()
		t.Fatalf("update:install should not be blocked by prepareMu, got: %v", err)
	}
	a.prepareMu.Unlock()

	a.updateMu.Lock()
	defer a.updateMu.Unlock()
	if _, err := a.dispatchRPC(t.Context(), "update:install", nil); err == nil || err.Error() != "обновление уже скачивается" {
		t.Fatalf("concurrent update:install should be rejected, got: %v", err)
	}
}

func TestPrivateSessionExcludedFromRPC(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("LOCALAPPDATA", tmp)
	s, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewApp(s, PlatformHooks{})
	if err != nil {
		t.Fatal(err)
	}
	acc := store.Account{ID: "drasl:1", Type: "drasl", Username: "Alex", Session: "private-test-value"}
	if _, err = s.SaveAccount(acc, true); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"app:getState", "settings:update", "auth:selectAccount"} {
		raw := json.RawMessage("null")
		if method == "auth:selectAccount" {
			raw, _ = json.Marshal(acc.ID)
		}
		res, err := a.dispatchRPC(t.Context(), method, raw)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(res)
		if err != nil || bytes.Contains(b, []byte(acc.Session)) || bytes.Contains(b, []byte(`"session"`)) {
			t.Fatal(method, "private session returned")
		}
	}
}
