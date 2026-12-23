# Развёртывание Drasl + Caddy (`https://wergb.ru`)

> Статус на 2026-12-22: **Этап 1 выполнен** (конфиги подготовлены, `authlib-injector-1.2.8.jar` проверен с Java `25.0.5.1` и Purpur `26.3` build `2662` в изолированном тесте). Живой сервер `/opt/minecraft/server` и UFW **не изменялись**.

## Перед началом
1. Проверить DNS основного домена (на 2026-12-23 `dig +short A wergb.ru` уже возвращает `159.194.243.222`, `AAAA` пуст — в Beget ничего менять не требуется):
   ```bash
   dig +short A wergb.ru
   ```
   Ожидается `159.194.243.222`.

## Проверенные параметры совместимости
- `authlib-injector`: `1.2.8` (build `56`), SHA-256 `9c7f4343e6c82034958ffb48c14a2cb0c85928be7283103ce17da00c6d5a7b10`.
- `Purpur 26.3` (build `2662`) + `Java 25.0.5.1` + `authlib-injector 1.2.8`: в изолированном тесте успешно трансформированы `Property`, `MinecraftServicesDiscoveryService`, `HttpDiscoveryService`, `MinecraftServicesEnvironment`, `MinecraftServicesKeyInfo`; сервер запустился с `online-mode=true` до `Done` и завершился с кодом `0`.
- `Drasl v4.0.2`: проверены маршруты (`/auth/authenticate`, `/auth/refresh`, `/auth/invalidate`, `/web/registration`, `/web/register`, `/web/login`, `/drasl/api/*`), схема SQLite (`players.skin_hash`, `players.cape_hash`), пути `key.pkcs8`, `skin/<hash>.png`, `cape/<hash>.png` и все поля `config.toml`.
- `Caddyfile` использует плагин `rate_limit` (`github.com/mholt/caddy-ratelimit`), которого **нет в стандартном пакете Caddy из apt**. Собирать через `xcaddy` (или Go).

## Этап 2: установка на VPS (только после подтверждения)

### 1. Пользователи, каталоги и бэкап живого сервера
```bash
# Бэкап текущих конфигов и плагинов Minecraft
mkdir -p /opt/minecraft/backups/pre-drasl
cp -a /opt/minecraft/server/start.sh /opt/minecraft/server/server.properties /opt/minecraft/server/ops.json /opt/minecraft/backups/pre-drasl/
cp -a /opt/minecraft/server/plugins/AuthMe* /opt/minecraft/server/plugins/SkinsRestorer* /opt/minecraft/backups/pre-drasl/

# Отдельные системные пользователи для auth-стека
useradd --system --no-create-home --shell /usr/sbin/nologin drasl
useradd --system --no-create-home --shell /usr/sbin/nologin aetheris-caddy
mkdir -p /opt/aetheris-auth/bin /opt/aetheris-auth/share /etc/drasl /etc/aetheris-caddy /var/backups/aetheris-drasl
chown drasl:drasl /var/backups/aetheris-drasl
chmod 0700 /var/backups/aetheris-drasl
```

### 2. Установка бинарников Drasl `v4.0.2`, Caddy (с `caddy-ratelimit`) и `authlib-injector`
Собирать `drasl` и `caddy` лучше на локальной машине (чтобы не тратить свободную RAM на VPS) для `linux/amd64`:
```bash
# Локально или в отдельном build-окружении с Go:
# Drasl v4.0.2 (скопировать также его директорию data/assets/public в /opt/aetheris-auth/share/drasl)
git clone --depth 1 --branch v4.0.2 https://github.com/unmojang/drasl.git /tmp/drasl-src
# Собрать бинарник Drasl (проверить Makefile в репо, т.к. могут требоваться фронтенд-ассеты)
# Caddy с rate_limit:
go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest
xcaddy build --with github.com/mholt/caddy-ratelimit --output /tmp/caddy
```
Скачать и проверить `authlib-injector-1.2.8.jar`:
```bash
curl -fsSL -o /opt/aetheris-auth/share/authlib-injector-1.2.8.jar https://authlib-injector.yushi.moe/artifact/56/authlib-injector-1.2.8.jar
echo "9c7f4343e6c82034958ffb48c14a2cb0c85928be7283103ce17da00c6d5a7b10  /opt/aetheris-auth/share/authlib-injector-1.2.8.jar" | sha256sum -c -
```
Скопировать файлы из `deploy/auth/`:
- `config.toml` → `/etc/drasl/config.toml` (`chmod 0640`, владелец `root:drasl`)
- `Caddyfile` → `/etc/aetheris-caddy/Caddyfile` (`chmod 0640`, владелец `root:aetheris-caddy`)
- `backup.py` → `/opt/aetheris-auth/bin/backup.py` (`chmod 0750`, владелец `root:drasl`)
- `drasl.service`, `aetheris-caddy.service`, `drasl-backup.service`, `drasl-backup.timer` → `/etc/systemd/system/`

### 3. Включение сервисов и портов UFW
```bash
sudo -u aetheris-caddy /opt/aetheris-auth/bin/caddy validate --config /etc/aetheris-caddy/Caddyfile --adapter caddyfile
ufw allow 80/tcp
ufw allow 443/tcp
systemctl daemon-reload
systemctl enable --now drasl.service aetheris-caddy.service drasl-backup.timer
systemctl status drasl.service aetheris-caddy.service --no-pager
```
Проверить снаружи:
```bash
curl -fsS https://wergb.ru/authlib-injector
```
Внимание: первый зарегистрировавшийся с ником `F1NYAZ88` получит права администратора (`DefaultAdmins = ["F1NYAZ88"]`) — зарегистрируй его **первым**, до публикации ссылки игрокам!

*(Перед открытием регистрации можно временно стартовать с `RequireInvite = true`, зарегистрировать `F1NYAZ88`, проверить вход и только потом переключить `RequireInvite = false` и перезапустить `drasl.service`.)*

### 4. Переключение Minecraft-сервера (`Purpur 26.3`)
1. Остановить сервер: `systemctl stop minecraft.service`.
2. В `/opt/minecraft/server/start.sh` добавить перед `-jar`:
   ```bash
   -Dauthlibinjector.noLogFile=true -javaagent:/opt/aetheris-auth/share/authlib-injector-1.2.8.jar=https://wergb.ru
   ```
3. В `/opt/minecraft/server/server.properties`:
   ```properties
   online-mode=true
   ```
4. Временно убрать `AuthMe-6.0.1-Paper.jar` (переместить в `/opt/minecraft/backups/pre-drasl/`). `SkinsRestorer.jar` можно оставить выключенным/перемещённым после проверки нативных скинов Drasl.
5. Запустить: `systemctl start minecraft.service`.
6. Проверить:
   - вход из лаунчера Aetheris под `F1NYAZ88` без `/login`;
   - сохранение OP, инвентаря, территорий `PolitTerra`, `GravesX`, баланса `EssentialEconomy`;
   - отображение скина/плаща, работу `Simple Voice Chat` и `mc-panel`;
   - работу ежедневного бэкапа `systemctl start drasl-backup.service && ls -lh /var/backups/aetheris-drasl`.

## Мгновенный откат
Если что-то пошло не так после переключения:
```bash
systemctl stop minecraft.service
cp -a /opt/minecraft/backups/pre-drasl/start.sh /opt/minecraft/server/start.sh
cp -a /opt/minecraft/backups/pre-drasl/server.properties /opt/minecraft/server/server.properties
cp -a /opt/minecraft/backups/pre-drasl/AuthMe* /opt/minecraft/server/plugins/
# При необходимости вернуть SkinsRestorer:
cp -a /opt/minecraft/backups/pre-drasl/SkinsRestorer* /opt/minecraft/server/plugins/
systemctl start minecraft.service
```
Полная остановка auth-сервисов (если нужно освободить `80/443`):
```bash
systemctl disable --now aetheris-caddy.service drasl.service drasl-backup.timer
ufw delete allow 80/tcp
ufw delete allow 443/tcp
```
