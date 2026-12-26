# Aetheris Launcher

Лёгкий Minecraft-лаунчер на **Go** (`Edge WebView2` на Windows, нативное окно `GTK3 + WebKitGTK` на Linux) для сообщества сервера `159.194.243.222` (Minecraft `26.3` · Fabric).

## Архитектура
- `cmd/aetheris/` — точка входа (`main.go`), нативное окно WebView2 (`ui_windows.go`, `tray_windows.go`, `instance_windows.go`), нативное окно GTK3/WebKitGTK (`ui_linux.go`, `ui_linux_gtk.c`, `ui_linux_gtk.h`, `instance_linux.go`), ресурсы Windows (`rsrc_windows_amd64.syso`).
- `internal/app/` — HTTP/SSE/RPC-сервер для интерфейса и координация запуска игры (`server.go`).
- `internal/auth/` — Drasl Yggdrasil (`https://wergb.ru`), authlib-injector и Offline-авторизация по никнейму (UUID v3).
- `internal/buildinfo/` — единая версия релиза (`1.0.1`) и `User-Agent`.
- `internal/downloader/` — многопоточная загрузка файлов с атомарной записью и проверкой SHA-1.
- `internal/java/` — автопоиск и проверка версий Java (требуется Java 25+ для Minecraft `26.3`).
- `internal/launcher/` — объединение профилей `inheritsFrom`, проверка правил, распаковка natives, работа с `servers.dat` и запуск процесса.
- `internal/modpack/` — курируемый список модов `26.3` Fabric (`CuratedMods`, 30 модов оптимизации и QoL) и синхронизация через Modrinth API.
- `internal/platform/` — интеграция с ОС (DPAPI на Windows, диалоги, системная память, тёмный заголовок окна Windows).
- `internal/serverping/` — TCP-пинг сервера Minecraft (SLP), `DefaultServerIP = "159.194.243.222"`.
- `internal/skins/` — локальный рендер и кэш PNG-превью голов скинов Drasl.
- `internal/store/` — потокобезопасное хранилище конфигурации в `launcher-config.json`.
- `internal/updater/` — проверка и установка стабильных релизов GitHub с проверкой SHA-256.
- `internal/versions/` — манифест Mojang и установка Fabric Loader.
- `src/renderer/` — встроенный фронтенд (`//go:embed` в `embed.go`): `index.html`, `styles.css`, `bridge.js`, `renderer.js`, `assets/aetheris-logo.png`.
- `deploy/auth/` — конфиги Drasl, Caddyfile (с `rate_limit`), systemd-юниты, бэкапы и тема веб-кабинета.
- `tests/renderer.test.js` — Node.js модульные тесты фронтенда (`node --test tests/renderer.test.js`).

## Принятые решения по дизайну и UX
- Стиль: плоский Apple-минимализм, **без градиентов и тиснения** (`gradient(`, `inset ` не использовать).
- Темы: светлая и тёмная (при правках `<select>`/выпадающих меню и новых компонентов проверять контраст в обеих темах).
- Переключаемый эффект снега в интерфейсе.
- Прямое подключение к серверу `159.194.243.222` (`--quickPlayMultiplayer`).
- Целевая версия игры строго **Minecraft `26.3` + Fabric**.
- Windows-версия собирается как однофайловый портативный `.exe` без встроенного Chromium (~8.5 МБ).

## Команды проверки и сборки
- Проверка JS-синтаксиса:
  ```bash
  node --check src/renderer/renderer.js
  ```
- Статический анализ Go (Linux и Windows):
  ```bash
  go vet ./...
  GOOS=windows GOARCH=amd64 go vet ./...
  ```
- Тесты Go:
  ```bash
  go test -count=1 ./...
  ```
- Сборка Linux (требуются `gtk3` и `webkit2gtk-4.1`):
  ```bash
  go build -ldflags="-s -w" -o dist/aetheris ./cmd/aetheris
  ```
- Кросс-сборка портативного `.exe` для Windows (из Linux, без CGO):
  ```bash
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o dist/Aetheris-1.0.1-portable.exe ./cmd/aetheris
  ```
- Пересборка Windows-ресурсов иконки/манифеста (`cmd/aetheris/rsrc_windows_amd64.syso`):
  ```bash
  go-winres simply --arch amd64 --out cmd/aetheris/rsrc --icon build/icon.ico --manifest gui --product-version 1.0.1.0 --file-version 1.0.1.0 --product-name Aetheris --file-description "Aetheris Minecraft Launcher" --original-filename Aetheris.exe
  ```

После правок в Go-коде или во встроенном фронтенде (`src/renderer/`) пересобирай оба бинарника в `dist/`.
Ярлык Linux (`build/aetheris.desktop`) указывает на `/home/f1nya88/Projects/aetheris-launcher/dist/aetheris` и скопирован в `~/.local/share/applications/aetheris.desktop`.

## Текущее состояние (2026-12-26)
- Реализованы: Go-лаунчер (`1.0.1`) с WebView2 (Windows) и GTK3/WebKitGTK (Linux), Drasl Yggdrasil (`https://wergb.ru`) + authlib-injector + Offline UUID v3, локальный кэш голов скинов, плоский минималистичный UI со светлой/тёмной темами и 3 режимами снега, прямое подключение к `159.194.243.222` и продвижение в `servers.dat`, курируемая сборка `26.3` Fabric, автообновление через GitHub Releases (с кнопкой закрытия для трея) и конфиги развёртывания `deploy/auth/`.
- Тесты изолируют `APPDATA`/`LOCALAPPDATA` (Windows) и `XDG_CONFIG_HOME`/`HOME` (Linux/macOS), чтобы не затрагивать реальный конфиг пользователя.
- Проверки: `node --check`, `node --test tests/renderer.test.js`, `go vet` для Windows и Linux (`./internal/...`), `go test -count=1 ./...` и сборка `Aetheris` `.exe`.
