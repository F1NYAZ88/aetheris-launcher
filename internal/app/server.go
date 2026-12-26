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
	"aetheris-launcher/internal/skins"
	"aetheris-launcher/internal/store"
	"aetheris-launcher/internal/updater"
	"aetheris-launcher/internal/versions"
	"aetheris-launcher/src/renderer"
)

// PlatformHooks connect the backend service with OS-specific native UI windows/dialogs.
type PlatformHooks struct {
	SelectFolder     func() string
	SelectJava       func() string
	SetWindowTheme   func(dark bool)
	SetWindowVisible func(visible bool)
	AfterLaunch      func(string)
	Quit             func()
}

type sseEvent struct {
	Channel string
	Payload []byte
}

// App coordinates config storage, Minecraft launch lifecycle, SSE events, and RPC serving.
type App struct {
	store *store.Store
	skins *skins.Cache
	ygg   *auth.Yggdrasil
	hooks PlatformHooks
	token string

	prepareMu       sync.Mutex // Launch and manual sync both write to the same installation.
	updateMu        sync.Mutex // Self-update does not touch Minecraft files or running sessions.
	gameMu          sync.Mutex
	runningGame     *launcher.RunningGame
	restarting      bool
	updateInstalled bool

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
		skins: skins.New(),
		ygg:   auth.NewYggdrasil(),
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

func (a *App) TrayMode() bool { return a.store.GetPublicSettings().AfterLaunchAction == "tray" }

// KillRunningGame terminates an active game process on explicit request.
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
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "некорректный запрос"})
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
	// Serialize launcher self-updates independently of game preparation/runtime.
	if method == "update:install" {
		if !a.updateMu.TryLock() {
			return nil, errors.New("обновление уже скачивается")
		}
		defer a.updateMu.Unlock()
	}

	// Serialize game preparation and modpack writes with auth mutations.
	// Keep auth available while the game is already running (only block while launching/syncing).
	if method == "game:launch" || method == "game:restart" || method == "modpack:sync" || strings.HasPrefix(method, "auth:") {
		if !a.prepareMu.TryLock() {
			return nil, errors.New("уже идёт подготовка игры")
		}
		defer a.prepareMu.Unlock()
		a.gameMu.Lock()
		game := a.runningGame
		running := game != nil
		if method == "game:restart" && running {
			a.restarting = true
		}
		a.gameMu.Unlock()
		if method == "game:restart" {
			if !running {
				return nil, errors.New("игра не запущена")
			}
			a.Emit("launcher:progress", modpack.Progress{Stage: "restart", Message: "Завершение Minecraft…"})
			stopCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			err := game.Stop(stopCtx)
			cancel()
			a.gameMu.Lock()
			a.restarting = false
			a.gameMu.Unlock()
			if err != nil {
				return nil, err
			}
		} else if running && (method == "game:launch" || method == "modpack:sync") {
			return nil, errors.New("игра уже запущена")
		}
	}

	switch method {
	case "app:getState":
		settings := a.store.GetPublicSettings()
		installed := versions.GetInstalledVersions(settings.GameDir)
		pack := modpack.GetModpackStatus(settings.GameDir, settings.EnabledMods)
		a.gameMu.Lock()
		isRunning := a.runningGame != nil
		a.gameMu.Unlock()
		return map[string]any{
			"settings":          settings,
			"serverIp":          serverping.DefaultServerIP,
			"systemRamMb":       platform.SystemRAMMB(),
			"installedVersions": installed,
			"modpack":           pack,
			"isGameRunning":     isRunning,
		}, nil

	case "settings:update":
		partial, err := decodeParam[map[string]any](rawParams)
		if err != nil {
			return nil, err
		}
		updated := a.store.UpdateSettings(partial)
		if _, ok := partial["theme"]; ok && a.hooks.SetWindowTheme != nil {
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

	case "shell:openGameDir", "shell:openModsDir", "shell:openScreenshotsDir":
		dir := a.store.GetAll().GameDir
		switch method {
		case "shell:openModsDir":
			dir = filepath.Join(dir, "mods")
		case "shell:openScreenshotsDir":
			dir = filepath.Join(dir, "screenshots")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		return nil, platform.OpenPath(dir)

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

	case "skin:head":
		opt, err := decodeParam[struct {
			ID    string
			Force bool
		}](rawParams)
		if err != nil {
			return "", err
		}
		account := a.store.GetAccountByID(&opt.ID)
		if account == nil || account.Type != "drasl" {
			return "", nil
		}
		return a.skins.Get(ctx, account.UUID, opt.Force), nil

	case "auth:loginOffline":
		nick, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		acc, err := auth.CreateOfflineAccount(nick)
		if err != nil {
			return nil, err
		}
		return a.store.SaveAccount(acc, true)

	case "auth:loginDrasl":
		credentials, err := decodeParam[struct {
			Login    string `json:"login"`
			Password string `json:"password"`
		}](rawParams)
		if err != nil {
			return nil, errors.New("неверный формат данных входа")
		}
		acc, err := a.ygg.Login(ctx, credentials.Login, credentials.Password)
		if err != nil {
			return nil, err
		}
		return a.store.SaveAccount(acc, true)

	case "auth:refresh":
		id, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		acc := a.store.GetAccountByID(&id)
		if acc == nil || acc.Type != "drasl" {
			return nil, errors.New("профиль Aetheris не найден")
		}
		next, _, err := a.ygg.Refresh(ctx, *acc)
		if err != nil {
			return nil, err
		}
		return a.store.SaveAccount(next, false)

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
		acc := a.store.GetAccountByID(&id)
		if acc != nil && acc.Type == "drasl" {
			if err := a.ygg.Logout(ctx, *acc); err != nil {
				return nil, errors.New("не удалось отозвать токен в Drasl. Повторите выход или удалите сессию только на этом устройстве")
			}
		}
		return a.store.RemoveAccount(id)

	case "auth:forgetLocal":
		id, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		return a.store.RemoveAccount(id)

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

	case "update:check":
		return updater.Check(ctx)
	case "update:install":
		v, err := decodeParam[string](rawParams)
		if err != nil {
			return nil, err
		}
		if a.updateInstalled {
			return nil, errors.New("обновление уже подготовлено")
		}
		if err = updater.Install(ctx, v); err != nil {
			return nil, err
		}
		a.updateInstalled = true
		return true, nil

	case "game:launch", "game:restart":
		opts, _ := decodeParam[map[string]any](rawParams)
		cfg := a.store.GetAll()
		acc := a.store.GetAccountByID(cfg.SelectedAccountId)
		if acc == nil {
			return nil, errors.New("добавьте или выберите игровой аккаунт")
		}
		var accessToken string
		if acc.Type == "drasl" {
			a.Emit("launcher:progress", modpack.Progress{Stage: "auth", Message: "Обновление сессии Aetheris…"})
			next, token, err := a.ygg.Refresh(ctx, *acc)
			if err != nil {
				return nil, err
			}
			if _, err := a.store.SaveAccount(next, false); err != nil {
				return nil, err
			}
			accessToken = token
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

		// A JVM can exit before the launching goroutine has registered it.
		registered := make(chan struct{})
		rg, err := launcher.PrepareAndLaunch(
			ctx,
			targetVersion,
			*acc,
			accessToken,
			cfg,
			serverIP,
			func(p modpack.Progress) { a.Emit("launcher:progress", p) },
			queueLog,
			func(code int, errMsg string) {
				<-registered
				flushLogs()
				a.gameMu.Lock()
				a.runningGame = nil
				restarting := a.restarting
				a.gameMu.Unlock()
				if restarting {
					return
				}
				if (cfg.AfterLaunchAction == "minimize" || cfg.AfterLaunchAction == "tray") && a.hooks.SetWindowVisible != nil {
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

		if a.hooks.AfterLaunch != nil {
			a.hooks.AfterLaunch(cfg.AfterLaunchAction)
		}
		close(registered)
		return map[string]any{"pid": 1, "versionId": targetVersion}, nil

	case "app:quit":
		if a.hooks.Quit != nil {
			a.hooks.Quit()
			return true, nil
		}
		return false, nil

	case "game:kill":
		a.KillRunningGame()
		return true, nil

	default:
		return nil, fmt.Errorf("неизвестный RPC-метод: %s", method)
	}
}
