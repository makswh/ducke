# Архитектура модулей-скраперов для Ducke (v1)

Руководство для разработчиков сообщества по созданию внешних модулей-дополнений для автоматического сбора торрент- и DDL-каталогов в Ducke.

---

## 1. Обзор архитектуры

Ducke запускает внешние скраперы как изолированные дочерние процессы с декларативным описанием в файле `manifest.json` (`schemaVersion: 1`). Это позволяет писать модули на любом языке:

- **Go / Rust / C++** (`runtime.type: "binary"`) — единый бинарник без зависимостей;
- **Node.js** (`runtime.type: "node"`) — запуск через системный `node`;
- **Python** (`runtime.type: "python"`) — запуск через системный `python3` / `python`.

Команды **никогда** не запускаются через shell (`cmd /c` / `sh -c`) — аргументы передаются напрямую в `exec.CommandContext`, что защищает от инъекции команд и корректно работает с пробелами и спецсимволами на Windows, Linux и SteamDeck.

```mermaid
flowchart LR
    Ducke["Ducke (pkg/scrapers)"] -->|"args + DUCKE_* env"| Proc["Процесс модуля"]
    Proc -->|"stdout: NDJSON / текст"| Ducke
    Proc -->|"stderr: текст"| Ducke
    Proc -->|"Hydra JSON"| File["scrapers_data/&lt;addon&gt;/&lt;source&gt;.json"]
    File -->|"Авто-импорт"| DB["SQLite каталог Ducke"]
```

### Основные каталоги
- Установленные из `.zip` / URL модули: `<appDataDir>/scrapers/<addon-id>/`
- Персистентные данные (выходные JSON, кэш, сессии браузера): `<appDataDir>/scrapers_data/<addon-id>/`
- Пользовательское состояние (настройки, секреты, расписание, привязки локальных папок): `<appDataDir>/scrapers_state.json`

Где `<appDataDir>`:
- **Windows:** `%APPDATA%\Ducke\`
- **Linux / SteamDeck:** `~/.config/Ducke/`

---

## 2. Структура пакета модуля

```text
my-addon/
├── manifest.json       # Обязательный декларативный манифест (UTF-8)
├── scraper.exe         # Точка входа для Windows (для runtime.type="binary")
├── scraper             # Точка входа для Linux/SteamDeck (выставится chmod 0755)
└── README.md           # Опционально
```

> При упаковке в `.zip` допускается как `manifest.json` в корне архива, так и одна корневая папка-обёртка (`my-addon/manifest.json`).

---

## 3. Спецификация `manifest.json` (v1)

```json
{
  "schemaVersion": 1,
  "id": "my-tracker",
  "name": "My Tracker Scraper",
  "version": "1.0.0",
  "author": "Community Author",
  "description": "Собирает раздачи с example.org",
  "homepage": "https://github.com/user/ducke-my-tracker",
  "runtime": {
    "type": "binary",
    "entry": {
      "windows": "scraper.exe",
      "linux": "scraper",
      "darwin": "scraper-darwin"
    },
    "workdir": "{{data_dir}}",
    "timeoutSec": 1800,
    "args": [
      "{{source_id}}",
      { "when": "mode==update", "args": ["--update"] },
      "-o", "{{output}}",
      { "when": "cfg.concurrency", "args": ["-c", "{{cfg.concurrency}}"] },
      { "when": "cfg.cookie", "args": ["--cookie", "{{cfg.cookie}}"] }
    ],
    "env": {
      "MY_CUSTOM_FLAG": "1"
    },
    "sha256": {
      "windows": "...",
      "linux": "..."
    }
  },
  "settings": [
    {
      "key": "concurrency",
      "label": "Потоки",
      "type": "number",
      "default": 4,
      "min": 1,
      "max": 16
    }
  ],
  "sources": [
    {
      "id": "games",
      "name": "PC Games",
      "description": "Основной каталог игр",
      "outputFile": "games.json",
      "supportsUpdate": true,
      "supportsFull": true,
      "enabledByDefault": true,
      "settings": [
        {
          "key": "cookie",
          "label": "Cookie сессии",
          "type": "secret",
          "placeholder": "session=..."
        }
      ]
    }
  ]
}
```

### Корневые поля

| Поле | Обяз. | Описание |
|---|---|---|
| `schemaVersion` | Да | Должно быть `1`. |
| `id` | Да | Уникальный идентификатор модуля: `^[a-z0-9][a-z0-9_-]{1,47}$`. |
| `name` | Да | Отображаемое имя в UI Ducke. |
| `version` | Да | Версия (рекомендуется SemVer, например `"1.0.0"`). |
| `author` | Нет | Автор модуля. |
| `description` | Нет | Краткое описание. |
| `homepage` | Нет | Ссылка на репозиторий/документацию. |
| `runtime` | Да | Конфигурация запуска процесса. |
| `settings` | Нет | Общие настройки модуля (применяются ко всем источникам). |
| `sources` | Да | Массив источников (минимум 1). |

### Поля `runtime`

| Поле | Описание |
|---|---|
| `type` | `"binary"`, `"node"` или `"python"`. |
| `entry` | Относительные пути к точке входа: `windows`, `linux`, `darwin`, `default`. Абсолютные пути и `..` запрещены. |
| `workdir` | Рабочий каталог процесса: `"{{data_dir}}"` (по умолчанию) или `"{{addon_dir}}"`. |
| `timeoutSec` | Таймаут одного запуска в секундах (по умолчанию `1800`). |
| `args` | Массив шаблонов аргументов (строки и/или условные объекты `{"when", "args"}`). |
| `env` | Дополнительные переменные окружения (поддерживают шаблоны `{{...}}`). |
| `sha256` | Опциональные SHA-256 контрольные суммы бинарников/скриптов по платформам (`windows`, `linux`, `darwin`, `default`). |

### Шаблоны аргументов (`args`) и условия (`when`)

Поддерживаемые переменные подстановки:
- `{{addon_id}}` — идентификатор модуля;
- `{{source_id}}` — идентификатор запускаемого источника;
- `{{mode}}` — режим запуска: `"update"` или `"full"`;
- `{{output}}` — абсолютный путь к выходному Hydra JSON-файлу;
- `{{data_dir}}` — персистентный каталог данных модуля (`scrapers_data/<addon-id>`);
- `{{addon_dir}}` — каталог, в котором установлен модуль;
- `{{cfg.<key>}}` — значение настройки (приоритет: `source.settings` → `addon.settings` → `default`).

Поддерживаемые выражения `when`:
- `"mode==update"`, `"mode==full"`, `"mode!=update"`, `"mode!=full"`;
- `"cfg.<key>"` (истина: непустая строка, ненулевое число, `true`);
- `"!cfg.<key>"` (отрицание).

### Типы полей `settings`

| Тип | Контрол в UI | Особенности |
|---|---|---|
| `string` | Текстовое поле | Обычная строка. |
| `secret` | Поле пароля с кнопкой показа/скрытия | Значение автоматически маскируется (`***`) во всех логах и ошибках. |
| `number` | Числовое поле | Поддерживает `min` и `max`. |
| `boolean` | Чекбокс | Передаётся как `true`/`false`. |
| `select` | Выпадающий список | Требует непустой массив `options: [{"value":"...","label":"..."}]`. |

### Поля `sources[]`

- `id` *(обяз.)* — уникальный ID источника внутри модуля (`^[a-z0-9][a-z0-9_-]{1,47}$`);
- `name` *(обяз.)* — название источника в UI и каталоге Ducke;
- `description` — краткое описание;
- `outputFile` — имя файла относительно `data_dir` (по умолчанию `<source_id>.json`);
- `supportsUpdate` — поддерживает ли инкрементальный режим (по умолчанию `true`);
- `supportsFull` — поддерживает ли полный сбор (по умолчанию `true`);
- `enabledByDefault` — включён ли источник сразу после установки (по умолчанию `true`);
- `args` — опциональное переопределение `runtime.args` только для этого источника;
- `settings` — дополнительные настройки только для этого источника.

---

## 4. Переменные окружения и протокол взаимодействия

### Переменные окружения (передаются всегда)

| Переменная | Пример значения |
|---|---|
| `DUCKE_PROTOCOL_VERSION` | `1` |
| `DUCKE_ADDON_ID` | `my-tracker` |
| `DUCKE_SOURCE_ID` | `games` |
| `DUCKE_MODE` | `update` или `full` |
| `DUCKE_OUTPUT_PATH` | `C:\Users\...\Ducke\scrapers_data\my-tracker\games.json` |
| `DUCKE_DATA_DIR` | `C:\Users\...\Ducke\scrapers_data\my-tracker` |
| `DUCKE_ADDON_DIR` | `C:\Users\...\Ducke\scrapers\my-tracker` |
| `DUCKE_CONFIG_JSON` | `{"concurrency":4,"cookie":"..."}` |

### Выходной Hydra JSON

Модуль должен записать валидный UTF-8 JSON-файл по пути `DUCKE_OUTPUT_PATH` (рекомендуется атомарно через `.tmp` + `rename`):

```json
{
  "name": "My Tracker | Games",
  "downloads": [
    {
      "title": "Example Game [Repack]",
      "uris": [
        "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567"
      ],
      "uploadDate": "2026-01-15T12:00:00Z",
      "fileSize": "12.5 GB"
    }
  ]
}
```

Поддерживаются как `magnet:` ссылки, так и прямые `http://`/`https://` ссылки (DDL). После успешного завершения процесса (exit code `0`) Ducke автоматически регистрирует файл как управляемый источник и запускает потоковый импорт в SQLite.

### Опциональный NDJSON-протокол в `stdout`

Любая строка `stdout`, начинающаяся с `{"type":`, разбирается Ducke как структурированное событие. Обычные текстовые строки из `stdout` и `stderr` (например, вывод существующих CLI-утилит) автоматически отображаются в живой консоли логов.

```json
{"type":"progress","stage":"scanning","current":3,"total":20,"message":"Страница 3 из 20"}
{"type":"log","level":"info","message":"Найдено 42 новых раздачи"}
{"type":"result","items":1250}
{"type":"error","message":"Требуется авторизация (cookie истёк)"}
```

Типы событий:
- `progress` — обновляет индикатор прогресса (`stage`, `current`, `total`, `message`).
- `log` — запись в консоль логов (`level`: `info` | `warn` | `error`, `message`).
- `result` — итоговое количество записей (`items`) и опциональный относительный путь к файлу (`output`, проверяется на выход за пределы `data_dir`).
- `error` — текст ошибки, который сохраняется в статусе источника при ненулевом коде возврата.

### Остановка и коды возврата
- Код выхода `0` — успех (Ducke проверяет, что выходной JSON существует и не пуст, и импортирует его).
- Любой ненулевой код — ошибка (сохраняется в `lastError`).
- При нажатии «Остановить» или закрытии Ducke:
  - на **Linux / SteamDeck** всей группе процессов отправляется `SIGTERM`, а через 3 секунды — `SIGKILL`;
  - на **Windows** дерево процессов завершается через `taskkill /PID <pid> /T /F`.

---

## 5. Примеры реализации

### Node.js (без зависимостей)
См. готовый пример в [docs/examples/minimal-node/](file:///d:/_app/Ducke/docs/examples/minimal-node/scraper.mjs).

```js
import fs from 'node:fs';
import path from 'node:path';

const outputPath = process.env.DUCKE_OUTPUT_PATH;
const cfg = JSON.parse(process.env.DUCKE_CONFIG_JSON || '{}');

const emit = (ev) => process.stdout.write(JSON.stringify(ev) + '\n');

emit({ type: 'progress', stage: 'scanning', current: 1, total: 1, message: 'Загрузка...' });

const payload = {
  name: 'Example Source',
  downloads: [
    {
      title: 'Sample Game',
      uris: ['magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567'],
      uploadDate: new Date().toISOString(),
      fileSize: '4.2 GB'
    }
  ]
};

const tmp = `${outputPath}.tmp`;
fs.mkdirSync(path.dirname(outputPath), { recursive: true });
fs.writeFileSync(tmp, JSON.stringify(payload), 'utf8');
fs.renameSync(tmp, outputPath);

emit({ type: 'result', items: payload.downloads.length });
```

### Python 3 (стандартная библиотека)

```python
import json
import os
from pathlib import Path

output_path = Path(os.environ["DUCKE_OUTPUT_PATH"])
mode = os.environ.get("DUCKE_MODE", "update")
cfg = json.loads(os.environ.get("DUCKE_CONFIG_JSON", "{}"))

print(json.dumps({"type": "progress", "stage": "scanning", "current": 1, "total": 2, "message": f"Mode: {mode}"}), flush=True)

data = {
    "name": "Python Example Source",
    "downloads": [
        {
            "title": "Example Python Game",
            "uris": ["magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567"],
            "uploadDate": "2026-01-15T12:00:00Z",
            "fileSize": "6.0 GB",
        }
    ],
}

output_path.parent.mkdir(parents=True, exist_ok=True)
tmp = output_path.with_suffix(".json.tmp")
tmp.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
tmp.replace(output_path)

print(json.dumps({"type": "result", "items": len(data["downloads"])}), flush=True)
```

### Go (бинарник)

```go
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	outPath := os.Getenv("DUCKE_OUTPUT_PATH")
	fmt.Println(`{"type":"progress","stage":"scanning","current":1,"total":1,"message":"Collecting"}`)

	payload := map[string]any{
		"name": "Go Example Source",
		"downloads": []map[string]any{
			{
				"title":      "Example Go Game",
				"uris":       []string{"magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567"},
				"uploadDate": "2026-01-15T12:00:00Z",
				"fileSize":   "8.5 GB",
			},
		},
	}

	b, _ := json.Marshal(payload)
	_ = os.MkdirAll(filepath.Dir(outPath), 0755)
	tmp := outPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		fmt.Printf(`{"type":"error","message":%q}`+"\n", err.Error())
		os.Exit(1)
	}
	_ = os.Rename(tmp, outPath)
	fmt.Println(`{"type":"result","items":1}`)
}
```

---

## 6. Подключение готового `hydra-scraper`

Готовый манифест под `hydra-scraper` лежит в [docs/examples/hydra-scraper/manifest.json](file:///d:/_app/Ducke/docs/examples/hydra-scraper/manifest.json).

1. Скопируйте `manifest.json` в папку рядом с `hydra-scraper.exe`.
2. Откройте в Ducke: **Настройки → Источники торрентов → Модули скрапинга → Подключить папку**.
3. Выберите папку с `hydra-scraper.exe` и `manifest.json` (файлы **не** копируются — используются на месте, сохраняются ваши `.cache_*.json` и профили браузера).
4. При необходимости настройте параметры (потоки, лимит страниц, cookie, прокси, расписание) и нажмите **Обновить**.

---

## 7. Безопасность и упаковка релиза

- Перед установкой `.zip` или архива по ссылке Ducke показывает пользователю подтверждение о запуске внешнего кода.
- При распаковке `.zip` действуют защита от **zip-slip**, лимит **2000 файлов**, **500 МБ** распакованных данных и **200 МБ** на загрузку по URL.
- Все значения полей `type: "secret"` автоматически заменяются на `***` в логах и сообщениях об ошибках.
- Для кроссплатформенного релиза собирайте бинарники под `windows/amd64` (`scraper.exe`) и `linux/amd64` (`scraper` для SteamDeck), указывайте оба пути в `runtime.entry` и по возможности добавляйте `runtime.sha256`.
