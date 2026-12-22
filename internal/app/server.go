package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aetheris-launcher/internal/auth"
	"aetheris-launcher/internal/java"
	"aetheris-launcher/internal/launcher"
	"aetheris-launcher/internal/modpack"
	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/serverping"
	"aetheris-launcher/internal/store"
	"aetheris-launcher/internal/versions"
	"aetheris-launcher/src/renderer"
)

// PlatformHooks connect the backend service with OS-specific native UI windows/dialogs.
type PlatformHooks struct {
	SelectFolder     func() string
	SelectJava       func() string
	SetWindowTheme   func(dark bool)
	SetWindowVisible func(visible bool)
}

type sseEvent struct {
	Channel string
	Payload []byte
}

// App coordinates config storage, Minecraft launch lifecycle, SSE events, and RPC serving.
type App struct {
	store *store.Store
	hooks PlatformHooks
	token string

	gameMu      sync.Mutex
	runningGame *launcher.RunningGame

	subsMu sync.Mutex
	subs   map[chan sseEvent]struct{}
}

// NewApp creates the launcher application controller and generates an ephemeral auth token.
func NewApp(cfgStore *store.Store, hooks PlatformHooks) (*App, error) {
	tokBytes := make([]byte, 24)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, err
	}
	return &App{
		store: cfgStore,
		hooks: hooks,
		token: hex.EncodeToString(tokBytes),
		subs:  make(map[chan sseEvent]struct{}),
	}, nil
}

// Emit broadcasts a structured event to connected UI SSE clients.
func (a *App) Emit(channel string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := sseEvent{Channel: channel, Payload: b}
	a.subsMu.Lock()
	for ch := range a.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	a.subsMu.Unlock()
}

// KillRunningGame terminates an active game process on shutdown.
func (a *App) KillRunningGame() {
	a.gameMu.Lock()
	rg := a.runningGame
	a.gameMu.Unlock()
	if rg != nil {
		_ = rg.Kill()
	}
}

// StartHTTP starts the localhost asset + RPC + SSE server on an ephemeral loopback port.
func (a *App) StartHTTP() (string, func(), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/events", a.handleSSE)
	mux.HandleFunc("/api/rpc", a.handleRPC)
	mux.HandleFunc("/", a.handleAssets)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	stop := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	return "http://" + ln.Addr().String() + "/", stop, nil
}

func (a *App) handleAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cleanPath := strings.TrimPrefix(r.URL.Path, "/")
	if cleanPath == "" {
		cleanPath = "index.html"
	}

	if cleanPath == "bridge.js" {
		raw, err := fs.ReadFile(renderer.Assets, "bridge.js")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		injected := strings.Replace(string(raw), "__AETHERIS_TOKEN__", a.token, 1)
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(injected))
		return
	}

	data, err := fs.ReadFile(renderer.Assets, cleanPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(cleanPath, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case strings.HasSuffix(cleanPath, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(cleanPath, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(cleanPath, ".png"):
		w.Header().Set("Content-Type", "image/png")
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (a *App) handleSSE(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") != a.token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseEvent, 128)
	a.subsMu.Lock()
	a.subs[ch] = struct{}{}
	a.subsMu.Unlock()
	defer func() {
		a.subsMu.Lock()
		delete(a.subs, ch)
		a.subsMu.Unlock()
	}()

	_, _ = w.Write([]byte(": ok\n\n"))
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Channel, ev.Payload)
			flusher.Flush()
		}
	}
}

func (a *App) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("X-Aetheris-Token") != a.token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	res, err := a.dispatchRPC(r.Context(), req.Method, req.Params)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeParam[T any](raw json.RawMessage) (T, error) {
	var zero T
	if len(raw) == 0 || string(raw) == "null" {
		return zero, nil
	}
	var out T
	err := json.Unmarshal(raw, &out)
	return out, err
}

func (a *App) dispatchRPC(ctx context.Context, method string, rawParams json.RawMessage) (any, error) {
	switch method {
	case "app:getState":
		settings := a.store.GetPublicSettings()
		installed := versions.GetInstalledVersions(settings.GameDir)
		javas := java.DetectJavaInstallations()
		if javas == nil {
			javas = []java.Installation{}
		}
		pack := modpack.GetModpackStatus(settings.GameDir, settings.EnabledMods)
		a.gameMu.Lock()
		isRunning := a.runningGame != nil
		a.gameMu.Unlock()
		return map[string]any{
			"settings":          settings,
			"serverIp":          serverping.DefaultServerIP,
			"systemRamMb":       platform.SystemRAMMB(),
			"installedVersions": installed,
			"javaInstallations": javas,
			"modpack":           pack,
			"isGameRunning":     isRunning,
		}, nil

	case "settings:update":
		partial, err := decodeParam[map[string]any](rawParams)
		if err != nil {
			return nil, err
		}
		updated := a.store.UpdateSettings(partial)
		if a.hooks.SetWindowTheme != nil {
			a.hooks.SetWindowTheme(updated.Theme != "light")
		}
		return updated, nil

	case "window:setTheme":
		theme, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		if a.hooks.SetWindowTheme != nil {
			a.hooks.SetWindowTheme(theme != "light")
		}
		return true, nil

	case "dialog:selectFolder":
		if a.hooks.SelectFolder != nil {
			p := a.hooks.SelectFolder()
			if p == "" {
				return nil, nil
			}
			return p, nil
		}
		p := platform.SelectFolderDialog(0, "Выберите папку Minecraft")
		if p == "" {
			return nil, nil
		}
		return p, nil

	case "dialog:selectJava":
		if a.hooks.SelectJava != nil {
			p := a.hooks.SelectJava()
			if p == "" {
				return nil, nil
			}
			return p, nil
		}
		p := platform.SelectJavaDialog(0)
		if p == "" {
			return nil, nil
		}
		return p, nil

	case "server:ping":
		addr, _ := decodeParam[string](rawParams)
		if strings.TrimSpace(addr) == "" {
			addr = serverping.DefaultServerIP
		}
		return serverping.PingMinecraftServer(addr, 4*time.Second), nil

	case "shell:openGameDir":
		dir := a.store.GetAll().GameDir
		_ = os.MkdirAll(dir, 0o755)
		return nil, platform.OpenPath(dir)

	case "shell:openModsDir":
		modsDir := filepath.Join(a.store.GetAll().GameDir, "mods")
		_ = os.MkdirAll(modsDir, 0o755)
		return nil, platform.OpenPath(modsDir)

	case "shell:openExternal":
		u, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		return nil, platform.OpenExternal(u)

	case "java:detect":
		list := java.DetectJavaInstallations()
		if list == nil {
			return []java.Installation{}, nil
		}
		return list, nil

	case "auth:loginOffline":
		nick, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		acc, err := auth.CreateOfflineAccount(nick)
		if err != nil {
			return nil, err
		}
		a.store.UpsertAccount(acc)
		return a.store.UpdateSettings(map[string]any{"selectedAccountId": acc.ID}), nil

	case "auth:selectAccount":
		id, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		return a.store.UpdateSettings(map[string]any{"selectedAccountId": id}), nil

	case "auth:removeAccount":
		id, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		return a.store.RemoveAccount(id), nil

	case "modpack:getStatus":
		cfg := a.store.GetPublicSettings()
		return modpack.GetModpackStatus(cfg.GameDir, cfg.EnabledMods), nil

	case "modpack:setEnabled":
		slugs, err := decodeParam[[]string](rawParams)
		if err != nil {
			return nil, err
		}
		updated := a.store.UpdateSettings(map[string]any{"enabledMods": slugs})
		return modpack.GetModpackStatus(updated.GameDir, updated.EnabledMods), nil

	case "modpack:sync":
		force, _ := decodeParam[bool](rawParams)
		cfg := a.store.GetAll()
		versionID, err := versions.EnsureTargetFabricInstalled(ctx, cfg.GameDir, func(p modpack.Progress) {
			a.Emit("launcher:progress", p)
		})
		if err != nil {
			return nil, err
		}
		_, err = modpack.SyncModpackTarget(
			ctx,
			cfg.GameDir,
			cfg.EnabledMods,
			force,
			func(p modpack.Progress) { a.Emit("launcher:progress", p) },
			func(line string) { a.Emit("launcher:log", line) },
		)
		if err != nil {
			return nil, err
		}
		a.Emit("launcher:progress", modpack.Progress{
			Stage:   "idle",
			Message: fmt.Sprintf("Сборка %s (Fabric) синхронизирована и готова!", modpack.TargetMCVersion),
			Percent: 100,
		})
		return map[string]any{
			"versionId":         versionID,
			"installedVersions": versions.GetInstalledVersions(cfg.GameDir),
			"modpack":           modpack.GetModpackStatus(cfg.GameDir, cfg.EnabledMods),
		}, nil

	case "game:launch":
		a.gameMu.Lock()
		if a.runningGame != nil {
			a.gameMu.Unlock()
			return nil, errors.New("игра уже запущена")
		}
		a.gameMu.Unlock()

		opts, _ := decodeParam[map[string]any](rawParams)
		cfg := a.store.GetAll()
		acc := a.store.GetAccountByID(cfg.SelectedAccountId)
		if acc == nil {
			return nil, errors.New("добавьте или выберите игровой аккаунт")
		}

		targetVersion, err := versions.EnsureTargetFabricInstalled(ctx, cfg.GameDir, func(p modpack.Progress) {
			a.Emit("launcher:progress", p)
		})
		if err != nil {
			return nil, err
		}
		_, err = modpack.SyncModpackTarget(
			ctx,
			cfg.GameDir,
			cfg.EnabledMods,
			false,
			func(p modpack.Progress) { a.Emit("launcher:progress", p) },
			func(line string) { a.Emit("launcher:log", line) },
		)
		if err != nil {
			return nil, err
		}
		a.store.UpdateSettings(map[string]any{"selectedVersion": targetVersion})

		serverIP := serverping.DefaultServerIP
		if opts != nil {
			if rawIP, ok := opts["serverIp"].(string); ok && strings.TrimSpace(rawIP) != "" {
				serverIP = strings.TrimSpace(rawIP)
			}
		}

		var logBuf strings.Builder
		var logMu sync.Mutex
		var logTimer *time.Timer
		flushLogs := func() {
			logMu.Lock()
			if logTimer != nil {
				logTimer.Stop()
				logTimer = nil
			}
			text := logBuf.String()
			logBuf.Reset()
			logMu.Unlock()
			if text != "" {
				a.Emit("launcher:log", text)
			}
		}
		queueLog := func(chunk string) {
			logMu.Lock()
			logBuf.WriteString(chunk)
			if logBuf.Len() >= 16384 {
				text := logBuf.String()
				logBuf.Reset()
				if logTimer != nil {
					logTimer.Stop()
					logTimer = nil
				}
				logMu.Unlock()
				a.Emit("launcher:log", text)
				return
			}
			if logTimer == nil {
				logTimer = time.AfterFunc(80*time.Millisecond, flushLogs)
			}
			logMu.Unlock()
		}

		rg, err := launcher.PrepareAndLaunch(
			ctx,
			targetVersion,
			*acc,
			cfg,
			serverIP,
			func(p modpack.Progress) { a.Emit("launcher:progress", p) },
			queueLog,
			func(code int, errMsg string) {
				flushLogs()
				a.gameMu.Lock()
				a.runningGame = nil
				a.gameMu.Unlock()
				if a.hooks.SetWindowVisible != nil {
					a.hooks.SetWindowVisible(true)
				}
				a.Emit("launcher:exit", map[string]any{
					"code":         code,
					"errorMessage": errMsg,
				})
			},
		)
		if err != nil {
			return nil, err
		}

		a.gameMu.Lock()
		a.runningGame = rg
		a.gameMu.Unlock()

		if cfg.CloseLauncherOnStart && a.hooks.SetWindowVisible != nil {
			a.hooks.SetWindowVisible(false)
		}
		return map[string]any{"pid": 1, "versionId": targetVersion}, nil

	case "game:kill":
		a.KillRunningGame()
		return true, nil

	default:
		return nil, fmt.Errorf("неизвестный RPC-метод: %s", method)
	}
}
