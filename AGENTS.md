# Aetheris Launcher

Лёгкий Minecraft-лаунчер на **Go** (`Edge WebView2` на Windows, нативное окно `GTK3 + WebKitGTK` на Linux) для сообщества сервера `159.194.243.222` (Minecraft `26.3` · Fabric).

## Архитектура
- `cmd/aetheris/` — точка входа (`main.go`), нативное окно WebView2 (`ui_windows.go`), нативное окно GTK3/WebKitGTK (`ui_linux.go`, `ui_linux_gtk.c`, `ui_linux_gtk.h`), ресурсы Windows (`rsrc_windows_amd64.syso`).
- `internal/app/` — HTTP/SSE/RPC-сервер для интерфейса и координация запуска игры (`server.go`).
- `internal/auth/` — **только Offline-авторизация** по никнейму (UUID v3). Авторизация Microsoft удалена намеренно.
- `internal/downloader/` — многопоточная загрузка файлов с атомарной записью и проверкой SHA-1.
- `internal/java/` — автопоиск и проверка версий Java (требуется Java 25+ для Minecraft `26.3`).
- `internal/launcher/` — объединение профилей `inheritsFrom`, проверка правил, распаковка natives и запуск процесса.
- `internal/modpack/` — курируемый список модов `26.3` Fabric (`CuratedMods`, 30 модов оптимизации и QoL, включая `Xaero's World Map` без миникарты, `Simple Voice Chat`, `Emotecraft`, `BadOptimizations`) и синхронизация через Modrinth API.
- `internal/platform/` — интеграция с ОС (DPAPI, диалоги, системная память, тёмный заголовок окна Windows).
- `internal/serverping/` — TCP-пинг сервера Minecraft (SLP), `DefaultServerIP = "159.194.243.222"`.
- `internal/store/` — потокобезопасное хранилище конфигурации в `launcher-config.json`.
- `internal/versions/` — манифест Mojang и установка Fabric Loader.
- `src/renderer/` — встроенный фронтенд (`//go:embed` в `embed.go`): `index.html`, `styles.css`, `bridge.js`, `renderer.js`, `assets/`.

## Принятые решения по дизайну и UX
- Стиль: плоский Apple-минимализм, **без градиентов и тиснения** (`gradient(`, `inset ` не использовать).
- Темы: светлая и тёмная (при правках `<select>`/выпадающих меню и новых компонентов проверять контраст в обеих темах).
- На экране запуска (`#tab-play`) размещён таймер обратного отсчёта (`#countdownCard`) до запуска сервера `SERVER_LAUNCH_AT_MS = Date.parse('2026-12-26T16:00:00+03:00')` (26 декабря, 16:00 МСК). Кнопку игры таймер не блокирует; по наступлении времени `#countdownGrid` скрывается и показывается `#countdownLive` («Сервер запущен»).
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
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o dist/Aetheris-1.0.0-portable.exe ./cmd/aetheris
  ```
- Пересборка Windows-ресурсов иконки/манифеста (`cmd/aetheris/rsrc_windows_amd64.syso`):
  ```bash
  go-winres simply --arch amd64 --out cmd/aetheris/rsrc --icon build/icon.ico --manifest gui --product-version 1.0.0.0 --file-version 1.0.0.0 --product-name Aetheris --file-description "Aetheris Minecraft Launcher" --original-filename Aetheris.exe
  ```

После правок в Go-коде или во встроенном фронтенде (`src/renderer/`) пересобирай оба бинарника в `dist/`.
Ярлык Linux (`build/aetheris.desktop`) указывает на `/home/f1nya88/Projects/aetheris-launcher/dist/aetheris` и скопирован в `~/.local/share/applications/aetheris.desktop`.

## Текущее состояние (2026-12-22)
- Реализованы: переезд на Go, только Offline-авторизация, исправление выпадающих меню в тёмной теме, плоский минималистичный UI со светлой/тёмной темами и снегом, прямое подключение к `159.194.243.222`, сборка модов `26.3` Fabric, таймер обратного отсчёта до `2026-12-26T16:00:00+03:00`.
- Собраны бинарники `dist/aetheris` (~7.9 МБ) и `dist/Aetheris-1.0.0-portable.exe` (~8.5 МБ).
- Все проверки (`node --check`, `go vet` для Linux/Windows, `go test -count=1 ./...`) и модульный тест таймера проходили успешно.
- Интерактивный запуск окна GUI (GTK3/WebKitGTK на Linux и WebView2 на Windows) после добавления таймера вручную ещё не проверялся.
