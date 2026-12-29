# Ducke

<p align="center">
  <strong>Децентрализованная P2P-платформа сообщества, каталог контента и менеджер загрузок для ПК и Steam Deck</strong><br>
  <em>Обмен играми, фильмами, софтом и файлами напрямую между участниками без центральных файловых серверов — нативный клиент для Windows и Linux (SteamOS)</em>
</p>

<p align="center">
  <img src="frontend/src/assets/images/logo-universal.png" alt="Ducke" width="128" height="128" />
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Платформы-Windows%20%7C%20Linux%20%28SteamOS%29-1f2937" alt="Платформы" />
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" alt="Go 1.26" />
  <img src="https://img.shields.io/badge/Wails-v3.2-1f2937" alt="Wails v3.2" />
  <img src="https://img.shields.io/badge/Frontend-Svelte%205%20%2B%20TypeScript%20%2B%20TailwindCSS%20v4-FF3E00?logo=svelte&logoColor=white" alt="Frontend" />
  <img src="https://img.shields.io/badge/Лицензия-MIT-374151" alt="Лицензия MIT" />
</p>

---

## Сообщество (P2P)

Основная часть Ducke — децентрализованная P2P-сеть без регистрации, центральных аккаунтов и облачного хранения файлов.

- **Прямой P2P без файловых серверов**:
  - Обмен данными идёт напрямую между участниками по WebRTC DataChannel mesh (`pion/webrtc/v4`) с проверкой целостности `BLAKE3` и криптоидентификацией `Ed25519`.
  - Сигнальный сервер `ducke-signal` используется только для начального знакомства пиров (SDP/ICE) и эфемерного каталога публичных комнат. Файлы, чанки, изображения и сообщения через сервер не проходят.
- **Комнаты, чаты и личные сообщения**:
  - Приватные комнаты (по приглашению), публичный каталог комнат и личные диалоги с `@упоминаниями` и нативными системными уведомлениями.
  - Отправка файлов и изображений прямо в чат и ЛС: проверка типов, предупреждения для исполняемых/потенциально опасных расширений и установка Mark-of-the-Web (`Zone.Identifier`) на Windows.
  - Роли (владелец, модераторы, участники), баны, ротация ключей и двухшаговая криптографическая передача прав владельца комнаты.
- **Многокатегорийный каталог раздач**:
  - 7 категорий с подкатегориями и фильтрами: **Игры**, **Софт**, **Видео**, **Музыка**, **Книги**, **Моды**, **Другое**.
  - Автоопределение категории, метаданных и обложек по содержимому папки (Steam, iTunes, TVMaze, OpenLibrary), автосжатие обложек и публикация карточек раздач в чат.
  - Криптографически подписанные квитанции доставки, оценки, отзывы и профили качества раздач — подробнее в [docs/COMMUNITY_QUALITY.md](docs/COMMUNITY_QUALITY.md).
- **Прогрессивный P2P-стриминг видео**:
  - Просмотр фильмов и сериалов из раздач сообщества без предварительного скачивания через локальный HTTP Range-сервер (`127.0.0.1`) с приоритетной подкачкой начала/конца файла и буфера воспроизведения.
  - Встроенный полноэкранный плеер с горячими клавишами, буферизованной шкалой перемотки, конвертацией субтитров `SRT → WebVTT` и плейлистом серий.
  - Поддержка передачи потока во внешние плееры (`MPV`, `VLC`, `PotPlayer`, `MPC-HC` или системный).
  - Поддержка NTFS sparse-файлов на Windows и буферизации в памяти для файловых систем без sparse-поддержки (exFAT/FAT32).
- **P2P-обмен метаданными и безопасность**:
  - Автоматический обмен метаданными и отзывами Steam между участниками с настраиваемой политикой доверия, кворумом подтверждений и откатом данных при бане пира.
  - Санитизация HTML, никнеймов и аватаров; локальный кэш изображений с удалением EXIF; защита локального стриминг-сервера проверкой `Host` и `Origin`; глобальный GeoIP-фильтр стран.

---

## Свой сигнальный сервер (Linux VPS за 1 минуту)

Поднять собственный `ducke-signal` на любом Linux VPS (`amd64` / `arm64`, достаточно 1 vCPU и 256–512 МБ RAM) можно одной командой:

```bash
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash
```

Скрипт [deploy/signal/install.sh](deploy/signal/install.sh) автоматически скачает исходники, при необходимости подтянет временный Go toolchain, соберёт статический бинарник, создаст `systemd`-сервис, настроит автоматический HTTPS/WSS через Caddy (если указан домен) и опциональный TURN-релей для текста (лимит `32 КБ/с`), откроет порты в активном файерволе и проверит `/healthz`.

```bash
# Неинтерактивная установка с доменом (wss://signal.example.com/ws):
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --domain signal.example.com --yes

# Обновить только бинарник (конфиг и Caddy сохраняются):
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --update

# Полностью удалить сервис, бинарник и конфигурацию:
curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --uninstall
```

Подробная инструкция (Docker Compose + Caddy, ручная установка через Nginx/Certbot, все флаги и переменные окружения) находится в [deploy/signal/README.md](deploy/signal/README.md). Спецификация протокола: [docs/SIGNALING_SERVER_SPEC.md](docs/SIGNALING_SERVER_SPEC.md).

---

## Другие возможности

- **Два режима интерфейса**:
  - **Big Picture (SteamOS 3 / 10-Foot Mode)**: плоский консольный интерфейс для Steam Deck, экранов ТВ и геймпадов (автоопределение глифов `Xbox`, `PlayStation`, `Steam Deck` и клавиатуры). Включает плавающую верхнюю панель с поиском, левое главное меню и правое меню быстрого доступа, hero-главную, библиотеку из 3 вкладок (`Каталог`, `Избранное`, `Все`), автоматическую подгрузку при скролле и виртуализацию всех списков.
  - **Desktop Mode**: классический интерфейс с тёмной и светлой темами, системным треем, защитой от запуска второй копии (`SingleInstance`) и нативными системными уведомлениями.
- **Мультипротокольный загрузчик**:
  - **P2P (WebRTC Swarm)**, **BitTorrent** (LRU-пул дескрипторов без `mmap`, настройка `uTP`), **DDL** (многосегментная загрузка, DoH), **SFTP (SSH)** и **FTP** (включая импорт `FileZilla3.xml`).
  - Очередь загрузок, пауза/докачка, единый лимитер скорости загрузки/отдачи, глобальный GeoIP-фильтр стран.
  - Потоковая распаковка архивов (`ZIP`, `7-Zip`, `RAR`, `tar`) с отображением прогресса на экране загрузок и защитой от ZipSlip.
- **Каталог игр, метаданные и обновления**:
  - Интеграция со Steam Store и SteamGridDB, подборки, локальные коллекции, запуск установленных игр.
  - Подключаемые скрапер-аддоны — см. [docs/SCRAPER_ADDONS.md](docs/SCRAPER_ADDONS.md).
  - Встроенное автообновление из GitHub Releases с отображением списка изменений (включая корректный перезапуск на Linux).

---

## Стек технологий

- **Бэкенд**: [Go](https://go.dev/) `1.26`, [Wails v3.2](https://wails.io/), [SQLite](https://modernc.org/sqlite) (`modernc.org/sqlite`).
- **P2P и сеть**: `pion/webrtc/v4`, `pion/turn/v4`, `pion/stun/v3`, `gorilla/websocket`, `zeebo/blake3`, `anacrolix/torrent`, `pkg/sftp`, `jlaffaye/ftp`.
- **Фронтенд**: [Svelte 5](https://svelte.dev/), TypeScript, [Vite 6](https://vitejs.dev/), [TailwindCSS v4](https://tailwindcss.com/), `hls.js`, `lucide-svelte`, `phosphor-svelte`.

---

## Структура проекта

```text
Ducke/
├── app*.go                 # Wails v3 API между Go и Svelte (каталог, сообщество, загрузки, настройки)
├── main.go                 # Точка входа, окно, SingleInstance, трей и параметры WebView2
├── Taskfile.yml            # Задачи разработки и сборки Wails v3
├── cmd/ducke-signal/       # Сигнальный сервер ducke-signal (WSS, каталог комнат, STUN/TURN)
├── deploy/signal/          # Установщик install.sh, Docker Compose, Caddy, Nginx, systemd
├── pkg/
│   ├── community/          # WebRTC mesh, комнаты, чаты, ЛС, каталог раздач, стриминг, безопасность
│   ├── signalproto/        # Общий протокол сигналинга и криптографии Ed25519
│   ├── downloader/         # Загрузчик: P2P Swarm, BitTorrent, DDL/DoH, очередь, распаковка
│   ├── database/           # SQLite база данных, кэш метаданных, история загрузок, качество раздач
│   ├── geoip/              # Глобальный фильтр стран
│   ├── metadata/           # Клиенты Steam Store / SteamGridDB / iTunes / TVMaze / OpenLibrary
│   ├── remote/             # Клиенты FTP и SFTP
│   ├── scrapers/           # Поддержка подключаемых скрапер-аддонов
│   ├── updater/            # Автообновление из GitHub Releases (Windows / Linux)
│   ├── config/             # Конфигурация приложения и импорт FileZilla XML
│   ├── collections/        # Локальные коллекции и подборки
│   ├── launcher/           # Запуск установленных игр и приложений
│   ├── steam/              # Локальная интеграция со Steam
│   └── winshell/           # Интеграция с оболочкой Windows (иконка, панель задач)
├── frontend/               # Интерфейс Svelte 5 + TypeScript + Vite (Desktop и Big Picture)
├── addons/                 # Каталог скрапер-аддонов
├── build/                  # Конфигурация сборки Wails v3, манифесты Windows и Linux
└── docs/                   # Спецификации и руководства
```

---

## Разработка, сборка и тестирование

### Требования

- **Go**: `1.26+`
- **Node.js**: `18+` и `npm`
- **Wails v3 CLI**:
  ```bash
  go install github.com/wailsapp/wails/v3/cmd/wails3@latest
  ```

### Запуск в режиме разработки

```bash
git clone https://github.com/makswh/ducke.git
cd ducke
wails3 task dev
```

### Сборка клиента

**Windows:**
```bash
wails3 task build
# Результат: build/bin/Ducke.exe
```

**Linux / Steam Deck:**
```cmd
# На Windows через WSL:
build_linux.bat
```
```bash
# Напрямую в Linux:
chmod +x build_linux.sh
./build_linux.sh
```
Подробности по установке и запуску на Steam Deck: [docs/STEAM_OS.md](docs/STEAM_OS.md).

### Сборка сигнального сервера

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/signal/ducke-signal ./cmd/ducke-signal
```

### Тестирование

```bash
# Go тесты
go test ./...

# Проверка типов и тесты фронтенда
cd frontend
npm run check
node --test tests/*.test.mjs
```

---

## Документация

- [CHANGELOG.md](CHANGELOG.md) — история изменений релизов
- [deploy/signal/README.md](deploy/signal/README.md) — установка и настройка сигнального сервера `ducke-signal`
- [docs/SIGNALING_SERVER_SPEC.md](docs/SIGNALING_SERVER_SPEC.md) — спецификация протокола сигналинга
- [docs/COMMUNITY_QUALITY.md](docs/COMMUNITY_QUALITY.md) — оценки, квитанции доставки и профили качества раздач
- [docs/SCRAPER_ADDONS.md](docs/SCRAPER_ADDONS.md) — разработка скрапер-аддонов
- [docs/STEAM_OS.md](docs/STEAM_OS.md) — установка и настройка на SteamOS / Steam Deck

---

## Лицензия

Проект распространяется под лицензией MIT. Подробности см. в [LICENSE](LICENSE).
