# Hydra Scrapers — плагин для Ducke

Готовый модуль-скрапер для автоматического сбора и обновления игровых раздач из 8 источников.

## Поддерживаемые источники
1. **byXatab** (`xatab`) — `byxatab.com`
2. **RuTracker** (`rutracker`) — игровые разделы (поддержка `cookie`, зеркал, разделов и CDP)
3. **NNM-Club** (`nnmclub`) — раздел Win Игры (фильтр `--min-seeds`, разделы)
4. **Торрент-Игруха** (`igruha`) — `itorrents-igruha.org` (категории, `cookie`, CDP)
5. **EroTorrent** (`erotorrent`) — `erotorrent.org`
6. **GOG Archive** (`gog`) — `gog.squid.wtf` (magnet + DDL, опция `--no-goodies`)
7. **ByRutGame** (`byrutgame`) — каталог ByRutGame
8. **RutGames** (`rutgames`) — каталог RutGames

## Установка в Ducke

### Способ 1 — из готового `.zip` архива (рекомендуется)
1. Откройте Ducke → **Настройки → Источники торрентов → Модули скрапинга**.
2. Нажмите **Установить .zip** и выберите `hydra-scraper-v1.0.0-windows.zip`.
3. Подтвердите установку модуля.

### Способ 2 — подключение папки (linked)
1. Откройте **Настройки → Источники торрентов → Модули скрапинга**.
2. Нажмите **Подключить папку** и выберите `addons/hydra-scraper`.

## Примечания
- **RuTracker и Торрент-Игруха**: при защите Cloudflare / DDoS-Guard укажите актуальный `cookie` (поле скрытого типа — автоматически маскируется в логах) или включите **Обход через браузер (CDP)**.
- **Лимит страниц (`-p`)**: для первого быстрого теста можно указать `1` или `2`; значение `0` отключает ограничение.
- **Linux / SteamDeck**: данный пакет содержит Windows-бинарник `hydra-scraper.exe` (`sha256: dd528156c9b6bfcf6a7d54ee39ef931f4b87ee8db9dcd0ead3f9cfa7e9d6bbb5`). Для Linux/SteamDeck соберите бинарник под `linux/amd64` с именем `hydra-scraper` и положите рядом с `manifest.json`.
- **Данные и кэш**: выходные JSON-файлы и кэш сохраняются в `%APPDATA%\Ducke\scrapers_data\hydra-scraper\`.
