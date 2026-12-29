# Деплой сигнального сервера `ducke-signal`

`ducke-signal` — лёгкий stateless in-memory Go-сервер для начального знакомства P2P-пиров (WSS), эфемерного каталога публичных комнат и опционального STUN/TURN. База данных **не нужна**.

Для написания совместимого сервера на другом языке см. [docs/SIGNALING_SERVER_SPEC.md](../../docs/SIGNALING_SERVER_SPEC.md).

---

## Минимальные требования (бюджетный VPS)

- **CPU / RAM**: 1 vCPU, 256–512 MB RAM (достаточно на тысячи одновременных клиентов).
- **Диск**: ~20 MB (один статический бинарник, без БД и хранения логов сообщений).
- **Трафик**: минимальный — **никакие файлы, чанки игр, изображения, обложки и аватары через сервер не проходят**.
  - Макс. размер WebSocket-фрейма: `16 KiB`.
  - Макс. размер SDP/ICE `signal.payload.data`: `12 KiB`.
  - STUN binding: ~100 байт.
  - Опциональный TURN-релей (только текст при двойном Symmetric NAT) жёстко ограничен **`32 КБ/с` на аллокацию** (`SIGNAL_TURN_MAX_KBPS=32`).

---

## Готовые бинарники

После сборки бинарники лежат в `build/signal/`:
- `ducke-signal-linux-amd64` — стандартный x86_64 Linux VPS (Ubuntu/Debian/Alpine)
- `ducke-signal-linux-arm64` — ARM64 VPS (Oracle Free Tier, Hetzner CAX, Raspberry Pi)
- `ducke-signal-windows-amd64.exe` (также скопирован в `build/ducke-signal.exe`) — Windows / локальный тест

---

## Все флаги и переменные окружения

| Флаг CLI | ENV-переменная | По умолчанию | Описание |
| :--- | :--- | :--- | :--- |
| `--listen` | `SIGNAL_LISTEN` | `:8080` | Адрес HTTP/WebSocket сервера |
| `--public-ip` | `SIGNAL_PUBLIC_IP` | пусто | Публичный IPv4 для встроенного STUN/TURN |
| `--enable-stun` | `SIGNAL_ENABLE_STUN` | `true` | Включить встроенный STUN (если задан `public-ip` или включён TURN) |
| `--enable-turn` | `SIGNAL_ENABLE_TURN` | `false` | Включить встроенный TURN-релей для текста при Symmetric NAT |
| `--turn-port` | `SIGNAL_TURN_PORT` | `3478` | UDP-порт встроенного STUN/TURN |
| `--turn-secret` | `SIGNAL_TURN_SECRET` | пусто | Секрет HMAC-SHA1 для временных TURN-кредов (6 ч) |
| `--turn-realm` | `SIGNAL_TURN_REALM` | `ducke.local` | TURN realm |
| `--turn-min-port` | `SIGNAL_TURN_MIN_PORT` | `49152` | Начало диапазона UDP-портов релея |
| `--turn-max-port` | `SIGNAL_TURN_MAX_PORT` | `50152` | Конец диапазона UDP-портов релея |
| `--turn-max-kbps` | `SIGNAL_TURN_MAX_KBPS` | `32` | Жёсткий лимит скорости релея на одну аллокацию (КБ/с) |
| `--max-peers` | `SIGNAL_MAX_PEERS` | `10000` | Лимит одновременных онлайн-пиров |
| `--allow-public-dir` | `SIGNAL_ALLOW_PUBLIC_DIR` | `true` | Включить эфемерный каталог публичных комнат (TTL 60с) |
| `--stun-urls` | `SIGNAL_STUN_URLS` | `stun:stun.l.google.com:19302,stun:stun1.l.google.com:19302` | Список STUN URL, выдаваемых клиентам |

---

## Способ 1: Быстрая установка в 1 команду (Linux VPS, рекомендуется)

Скрипт [install.sh](install.sh) сам проверит систему, скачает актуальные исходники `ducke-signal`, при необходимости подтянет временный Go toolchain, соберёт статический бинарник, настроит `systemd`-сервис (и автоматический HTTPS/WSS через Caddy при указании домена), откроет нужные порты в активном файерволе и проверит `/healthz`.

**Интерактивная установка (задаст 2–3 простых вопроса):**
```bash
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash
```

**Автоматическая установка без вопросов:**
```bash
# По домену с автоматическим HTTPS/WSS (wss://signal.example.com/ws):
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --domain signal.example.com --yes

# С доменом и встроенным TURN-релеем (только текст при Symmetric NAT, лимит 32 КБ/с):
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --domain signal.example.com --turn --yes
```

**Обновление и удаление:**
```bash
# Обновить только бинарник (конфиг и Caddy сохраняются):
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --update

# Полностью удалить сервис, бинарник и конфиг:
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --uninstall
```

---

## Способ 2: Docker Compose + Caddy (авто-TLS `wss://`)

Самый быстрый способ для продакшена в Docker:

1. Направьте A-запись домена (например, `signal.example.com`) на IP вашего VPS.
2. Перейдите в `deploy/signal/`, укажите ваш домен в `Caddyfile`:
   ```caddy
   signal.example.com {
       reverse_proxy ducke-signal:8080
   }
   ```
3. Скопируйте `.env.example` в `.env`:
   ```bash
   cp .env.example .env
   ```
4. Запустите:
   ```bash
   docker compose up -d --build
   ```
5. Проверьте:
   ```bash
   curl https://signal.example.com/healthz
   ```

---

## Способ 3: Голый Linux VPS вручную (`systemd` + Nginx + Certbot)

Подходит, если Docker не используется — потребляет меньше 15 МБ RAM.

1. Скопируйте нужный бинарник на сервер (например, `ducke-signal-linux-amd64` или `arm64`):
   ```bash
   scp build/signal/ducke-signal-linux-amd64 user@your-vps:/tmp/ducke-signal
   ```
2. На сервере установите бинарник и системного пользователя:
   ```bash
   sudo mv /tmp/ducke-signal /usr/local/bin/ducke-signal
   sudo chmod 755 /usr/local/bin/ducke-signal
   sudo useradd -r -s /usr/sbin/nologin ducke-signal
   ```
3. Установите unit-файл `systemd` и запустите сервис:
   ```bash
   sudo cp ducke-signal.service /etc/systemd/system/ducke-signal.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now ducke-signal
   sudo systemctl status ducke-signal
   ```
4. Настройте TLS/WSS через Nginx (`nginx.conf`):
   ```bash
   sudo cp nginx.conf /etc/nginx/sites-available/ducke-signal.conf
   # замените signal.example.com на ваш домен
   sudo ln -s /etc/nginx/sites-available/ducke-signal.conf /etc/nginx/sites-enabled/
   sudo certbot --nginx -d signal.example.com
   sudo nginx -t && sudo systemctl reload nginx
   ```
5. Откройте порты в файерволе (`ufw`):
   ```bash
   sudo ufw allow 80/tcp
   sudo ufw allow 443/tcp
   # Только если включили встроенный STUN/TURN:
   # sudo ufw allow 3478/udp
   # sudo ufw allow 49152:50152/udp
   ```

---

## Способ 4: Локальный запуск на Windows

```powershell
.\build\signal\ducke-signal-windows-amd64.exe --listen 127.0.0.1:8080 --enable-turn=false
```

Адрес для локального клиента: `ws://127.0.0.1:8080/ws`.

---

## Опционально: включение встроенного TURN (для двойного Symmetric NAT)

По умолчанию TURN **выключен** (`SIGNAL_ENABLE_TURN=false`). Если нужно резервное реле для **текстовых** сообщений (чат/ЛС) между пользователями за жёстким Symmetric NAT / CGNAT:

1. Сгенерируйте секрет:
   ```bash
   openssl rand -hex 24
   ```
2. Задайте переменные окружения (в `.env` или в `ExecStart` `ducke-signal.service`):
   ```env
   SIGNAL_ENABLE_TURN=true
   PUBLIC_IP=<публичный_IPv4_сервера>
   TURN_SECRET=<сгенерированный_секрет>
   SIGNAL_TURN_MAX_KBPS=32
   ```
3. Откройте порты `3478/udp` и `49152-50152/udp` (в `docker-compose.yml` раскомментируйте проброс `49152-50152:49152-50152/udp`).

> Даже при включённом TURN клиенты Ducke **безусловно запрещают** передачу файлов, чанков игр и изображений через релей — они идут строго по прямому P2P.

---

## Подключение в клиенте Ducke

1. Откройте **Настройки → Сообщество**.
2. В блоке **Сигнальные серверы** добавьте `wss://signal.example.com/ws` (или `ws://127.0.0.1:8080/ws` локально).
3. Выберите его кликом и нажмите **«Тест»** — должен появиться отклик `Доступен (... мс) · v1.0`.
4. Нажмите **«Сохранить настройки»**.

---

## Мониторинг и проверка работоспособности

- **`GET /healthz`**:
  ```json
  {
    "status": "ok",
    "version": "1.0",
    "onlinePeers": 0,
    "activeRooms": 0,
    "publicRooms": 0,
    "turnEnabled": false
  }
  ```
- **`GET /metrics`** (Prometheus format, без персональных данных):
  - `ducke_signal_online_peers`
  - `ducke_signal_active_rooms`
  - `ducke_signal_public_rooms`
  - `ducke_signal_signals_relayed_total`
  - `ducke_signal_auth_failures_total`
