# Aetheris

Лёгкий Minecraft-лаунчер на **Go** (`Edge WebView2` на Windows, нативное окно `GTK3 + WebKitGTK` на Linux) для игры на сервере сообщества `159.194.243.222` (Minecraft `26.3` · Fabric):
- Прямой вход на сервер `159.194.243.222`. Лаунчер проверяет онлайн и пинг каждые 30 секунд на активном экране «Играть» до запуска игры. Обновить статус вручную можно кнопкой рядом с пингом.
- Автоматическая установка **Minecraft 26.3 + Fabric Loader**. Лаунчер получает данные и скачивает моды через **Modrinth API**, выполняя до четырёх запросов одновременно. Новые файлы проходят проверку SHA-1 во временной папке до замены прежней сборки.
- Авторизация **Offline** по никнейму (UUID v3). Если профиль ещё не создан, кнопка «Играть» откроет форму добавления.
- Автопоиск **Java 25+** при первом открытии настроек и проверка перед запуском игры. Можно настроить ОЗУ (`-Xms` / `-Xmx`), аргументы JVM и размер окна.
- Однофайловый портативный `.exe` для Windows без встроенного Chromium (~8.5 МБ).

## Интерфейс
- На главном экране зимняя панорама меняется вместе с темой. Снег включается отдельно. При системном ограничении движения снег и микроанимации отключаются.
- Таймер до открытия сервера 26 декабря 2026 года в 16:00 МСК не блокирует игру.
- Вкладка «Моды» позволяет искать по названию и описанию (`Ctrl+F`), а также показывать только включённые или выключенные моды. Изменения применяются при следующем запуске или по кнопке «Обновить».
- Кнопки «Скриншоты» и «Папка игры» открывают соответствующие каталоги. Внизу окна виден прогресс подготовки, подробные логи доступны на вкладке «Консоль».

## Запуск на Linux
```bash
/home/f1nya88/Projects/aetheris-launcher/dist/aetheris
```
Или из исходников (требуются установленные `gtk3` и `webkit2gtk-4.1`):
```bash
cd /home/f1nya88/Projects/aetheris-launcher
go run ./cmd/aetheris
```
Чтобы добавить ярлык в меню приложений Linux:
```bash
cp build/aetheris.desktop ~/.local/share/applications/aetheris.desktop
```

## Сборка портативного `.exe` для Windows (из Linux, без CGO)
```bash
cd /home/f1nya88/Projects/aetheris-launcher
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o dist/Aetheris-1.0.0-portable.exe ./cmd/aetheris
```
Для работы на Windows 10/11 используется системный **Microsoft Edge WebView2 Runtime** (установлен по умолчанию в большинстве систем) и **Java 25** (например, Eclipse Temurin с `adoptium.net`).

Для пересборки ресурсов иконки/манифеста Windows (`cmd/aetheris/rsrc_windows_amd64.syso`):
```bash
go-winres simply --arch amd64 --out cmd/aetheris/rsrc --icon build/icon.ico --manifest gui --product-version 1.0.0.0 --file-version 1.0.0.0 --product-name Aetheris --file-description "Aetheris Minecraft Launcher" --original-filename Aetheris.exe
```

## Структура проекта
- `cmd/aetheris/` — точка входа (`main.go`), нативное окно WebView2 для Windows (`ui_windows.go`), нативное окно GTK3/WebKitGTK для Linux (`ui_linux.go`, `ui_linux_gtk.c`), ресурсы `.syso`.
- `internal/app/` — HTTP/SSE/RPC-сервер для интерфейса и координация запуска игры.
- `internal/auth/` — генерация Offline UUID v3 и создание локального профиля.
- `internal/downloader/` — многопоточная загрузка с атомарной записью и проверкой SHA-1.
- `internal/java/` — автопоиск и проверка версий Java.
- `internal/launcher/` — объединение профилей `inheritsFrom`, проверка правил, распаковка natives и запуск процесса.
- `internal/modpack/` — курируемый список модов 26.3 Fabric и синхронизация с Modrinth.
- `internal/platform/` — интеграция с ОС (DPAPI, диалоги выбора, системная память, тёмный заголовок окна Windows).
- `internal/serverping/` — TCP-пинг сервера Minecraft (SLP).
- `internal/store/` — потокобезопасное хранилище конфигурации в `launcher-config.json`.
- `internal/versions/` — манифест Mojang и установка Fabric Loader.
- `src/renderer/` — встроенный фронтенд (`//go:embed`: `index.html`, `styles.css`, `bridge.js`, `renderer.js`, `assets/`).
