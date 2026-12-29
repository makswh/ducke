#!/usr/bin/env bash
set -euo pipefail

# ==============================================================================
# Ducke Signaling Server — одноразовый установщик для Linux VPS
#
# Быстрый запуск (интерактивно):
#   curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash
#
# Примеры:
#   curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --domain signal.example.com --yes
#   curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --update
#   curl -fsSL https://raw.githubusercontent.com/makswh/ducke/main/deploy/signal/install.sh | sudo bash -s -- --uninstall
# ==============================================================================

REPO_OWNER="makswh"
REPO_NAME="ducke"
REPO_REF="main"
REPO_URL=""
LOCAL_SRC=""

DOMAIN=""
LISTEN_PORT="8080"
PORT_EXPLICIT=0
ENABLE_TURN=""
PUBLIC_IP=""
TURN_PORT="3478"
TURN_MIN_PORT="49152"
TURN_MAX_PORT="50152"
TURN_MAX_KBPS="32"
MAX_PEERS="10000"
ALLOW_PUBLIC_DIR="true"

NON_INTERACTIVE=0
MODE="install" # install | update | uninstall

INSTALL_BIN="/usr/local/bin/ducke-signal"
ENV_FILE="/etc/ducke-signal.env"
SERVICE_NAME="ducke-signal"
SERVICE_USER="ducke-signal"
SERVICE_FILE="/etc/systemd/system/ducke-signal.service"

CADDY_BIN="/usr/local/bin/caddy"
CADDY_DIR="/etc/ducke-signal-caddy"
CADDY_FILE="${CADDY_DIR}/Caddyfile"
CADDY_MARKER="${CADDY_DIR}/.managed-caddy"
CADDY_SERVICE_FILE="/etc/systemd/system/ducke-caddy.service"

BUILD_DIR=""
GO_ARCH=""
SYSTEMD_ACTIVE=0
CADDY_CONFIGURED=0
CADDY_MODE="none" # none | managed | existing | skipped_busy | failed

# ------------------------------------------------------------------------------
# Вывод и цвета
# ------------------------------------------------------------------------------
if [ -t 1 ]; then
    C_RESET=$'\033[0m'
    C_BOLD=$'\033[1m'
    C_DIM=$'\033[2m'
    C_RED=$'\033[31m'
    C_GREEN=$'\033[32m'
    C_YELLOW=$'\033[33m'
    C_BLUE=$'\033[34m'
    C_CYAN=$'\033[36m'
else
    C_RESET=""
    C_BOLD=""
    C_DIM=""
    C_RED=""
    C_GREEN=""
    C_YELLOW=""
    C_BLUE=""
    C_CYAN=""
fi

info() { printf "%s[i]%s %s\n" "$C_BLUE" "$C_RESET" "$*"; }
ok()   { printf "%s[OK]%s %s\n" "$C_GREEN" "$C_RESET" "$*"; }
warn() { printf "%s[!]%s %s\n" "$C_YELLOW" "$C_RESET" "$*" >&2; }
err()  { printf "%s[ERR]%s %s\n" "$C_RED" "$C_RESET" "$*" >&2; }
step() { printf "\n%s==> %s%s\n" "$C_BOLD$C_CYAN" "$*" "$C_RESET"; }

cleanup() {
    if [ -n "$BUILD_DIR" ] && [ -d "$BUILD_DIR" ]; then
        rm -rf "$BUILD_DIR"
    fi
}
trap cleanup EXIT

usage() {
    cat <<'EOF'
Установка, обновление и удаление сигнального сервера ducke-signal на Linux.

Использование:
  sudo bash install.sh [опции]

Опции:
  --domain <host>       Домен для автоматического HTTPS/WSS (через Caddy)
  --port <num>          Порт HTTP/WebSocket сервера (по умолчанию: 8080)
  --turn                Включить встроенный TURN-релей (только текст, 32 КБ/с)
  --no-turn             Явно отключить встроенный TURN-релей
  --public-ip <ip>      Публичный IPv4 сервера (по умолчанию определяется сам)
  --branch <ref>        Ветка или тег репозитория (по умолчанию: main)
  --repo <url>          Свой git-репозиторий для скачивания исходников
  --local <dir>         Собрать из локальной директории с исходниками Ducke
  -y, --yes             Неинтерактивный режим (без вопросов, значения по умолчанию)
  --update              Только скачать, пересобрать бинарник и перезапустить сервис
  --uninstall           Полностью удалить сервис, бинарник и конфигурацию
  -h, --help            Показать эту справку

Примеры:
  sudo bash install.sh
  sudo bash install.sh --domain signal.example.com --yes
  sudo bash install.sh --domain signal.example.com --turn --yes
  sudo bash install.sh --update
  sudo bash install.sh --uninstall
EOF
}

# ------------------------------------------------------------------------------
# Аргументы CLI
# ------------------------------------------------------------------------------
require_arg() {
    local opt="$1"
    local val="${2:-}"
    if [ -z "$val" ] || [[ "$val" == -* ]]; then
        err "Опция ${opt} требует значение."
        exit 1
    fi
}

while [ $# -gt 0 ]; do
    case "$1" in
        --domain)
            require_arg "$1" "${2:-}"
            DOMAIN="$2"
            shift 2
            ;;
        --domain=*)
            DOMAIN="${1#*=}"
            shift
            ;;
        --port)
            require_arg "$1" "${2:-}"
            LISTEN_PORT="$2"
            PORT_EXPLICIT=1
            shift 2
            ;;
        --port=*)
            LISTEN_PORT="${1#*=}"
            PORT_EXPLICIT=1
            shift
            ;;
        --turn)
            ENABLE_TURN="true"
            shift
            ;;
        --no-turn)
            ENABLE_TURN="false"
            shift
            ;;
        --public-ip)
            require_arg "$1" "${2:-}"
            PUBLIC_IP="$2"
            shift 2
            ;;
        --public-ip=*)
            PUBLIC_IP="${1#*=}"
            shift
            ;;
        --branch)
            require_arg "$1" "${2:-}"
            REPO_REF="$2"
            shift 2
            ;;
        --branch=*)
            REPO_REF="${1#*=}"
            shift
            ;;
        --repo)
            require_arg "$1" "${2:-}"
            REPO_URL="$2"
            shift 2
            ;;
        --repo=*)
            REPO_URL="${1#*=}"
            shift
            ;;
        --local)
            require_arg "$1" "${2:-}"
            LOCAL_SRC="$2"
            shift 2
            ;;
        --local=*)
            LOCAL_SRC="${1#*=}"
            shift
            ;;
        -y|--yes)
            NON_INTERACTIVE=1
            shift
            ;;
        --update)
            MODE="update"
            shift
            ;;
        --uninstall)
            MODE="uninstall"
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            err "Неизвестный параметр: $1"
            echo "Запустите с --help для списка доступных опций." >&2
            exit 1
            ;;
    esac
done

# ------------------------------------------------------------------------------
# Вспомогательные функции
# ------------------------------------------------------------------------------
is_valid_ipv4() {
    local ip="$1"
    if [[ ! "$ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
        return 1
    fi
    local IFS='.'
    local -a octets
    read -r -a octets <<< "$ip"
    local o
    for o in "${octets[@]}"; do
        if [ "$o" -gt 255 ]; then
            return 1
        fi
    done
    return 0
}

is_valid_port() {
    local p="$1"
    [[ "$p" =~ ^[0-9]+$ ]] && [ "$p" -ge 1 ] && [ "$p" -le 65535 ]
}

is_valid_domain() {
    local d="$1"
    [[ "$d" =~ ^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$ ]]
}

normalize_domain() {
    local d="$1"
    d="${d#http://}"
    d="${d#https://}"
    d="${d#ws://}"
    d="${d#wss://}"
    d="${d%%/*}"
    d="${d%%:*}"
    printf "%s" "$d" | tr '[:upper:]' '[:lower:]'
}

has_tty() {
    [ "$NON_INTERACTIVE" -eq 0 ] && [ -r /dev/tty ]
}

ask_prompt() {
    local prompt="$1"
    local default_val="${2:-}"
    local answer=""
    if ! has_tty; then
        printf "%s" "$default_val"
        return 0
    fi
    if [ -n "$default_val" ]; then
        printf "%s [%s]: " "$prompt" "$default_val" > /dev/tty
    else
        printf "%s: " "$prompt" > /dev/tty
    fi
    IFS= read -r answer < /dev/tty || answer=""
    if [ -z "$answer" ]; then
        printf "%s" "$default_val"
    else
        printf "%s" "$answer"
    fi
}

ask_yes_no() {
    local prompt="$1"
    local default_ans="${2:-n}" # y | n
    local hint="[y/N]"
    if [ "$default_ans" = "y" ]; then
        hint="[Y/n]"
    fi
    if ! has_tty; then
        [ "$default_ans" = "y" ]
        return $?
    fi
    local answer=""
    printf "%s %s: " "$prompt" "$hint" > /dev/tty
    IFS= read -r answer < /dev/tty || answer=""
    answer="$(printf "%s" "$answer" | tr '[:upper:]' '[:lower:]')"
    if [ -z "$answer" ]; then
        [ "$default_ans" = "y" ]
        return $?
    fi
    case "$answer" in
        y|yes|д|да|1|true) return 0 ;;
        *) return 1 ;;
    esac
}

detect_public_ip() {
    local ip=""
    local url
    for url in "https://api.ipify.org" "https://ifconfig.me/ip" "https://icanhazip.com"; do
        ip="$(curl -4 -fsS --max-time 5 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
        if [ -n "$ip" ] && is_valid_ipv4 "$ip"; then
            printf "%s" "$ip"
            return 0
        fi
    done
    return 1
}

is_systemd_active() {
    command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]
}

port_in_use() {
    local port="$1"
    if command -v ss >/dev/null 2>&1; then
        ss -tlnH 2>/dev/null | awk '{print $4}' | grep -Eq "(:|\])${port}$"
        return $?
    elif command -v netstat >/dev/null 2>&1; then
        netstat -tln 2>/dev/null | awk '{print $4}' | grep -Eq "(:|\])${port}$"
        return $?
    fi
    return 1
}

generate_secret() {
    if command -v openssl >/dev/null 2>&1; then
        openssl rand -hex 24
    else
        od -An -tx1 -N24 /dev/urandom | tr -d ' \n'
    fi
}

# ------------------------------------------------------------------------------
# Проверки окружения
# ------------------------------------------------------------------------------
preflight() {
    if [ "$(uname -s)" != "Linux" ]; then
        err "Этот скрипт предназначен только для Linux."
        exit 1
    fi

    if [ "${EUID:-$(id -u)}" -ne 0 ]; then
        err "Нужны права root для установки сервиса и бинарника."
        echo "Запустите команду с sudo:" >&2
        echo "  sudo bash $0" >&2
        exit 1
    fi

    local arch
    arch="$(uname -m)"
    case "$arch" in
        x86_64|amd64)   GO_ARCH="amd64" ;;
        aarch64|arm64)  GO_ARCH="arm64" ;;
        *)
            err "Неподдерживаемая архитектура процессора: ${arch} (нужен x86_64 или arm64)."
            exit 1
            ;;
    esac

    if is_systemd_active; then
        SYSTEMD_ACTIVE=1
    fi
}

# ------------------------------------------------------------------------------
# Удаление
# ------------------------------------------------------------------------------
do_uninstall() {
    step "Удаление ducke-signal"

    if [ "$SYSTEMD_ACTIVE" -eq 1 ]; then
        if [ -f "$SERVICE_FILE" ]; then
            systemctl disable --now "$SERVICE_NAME" >/dev/null 2>&1 || true
            rm -f "$SERVICE_FILE"
            ok "Сервис ${SERVICE_NAME} остановлен и удалён."
        fi
        if [ -f "$CADDY_SERVICE_FILE" ]; then
            systemctl disable --now ducke-caddy >/dev/null 2>&1 || true
            rm -f "$CADDY_SERVICE_FILE"
            ok "Сервис ducke-caddy остановлен и удалён."
        fi
        systemctl daemon-reload >/dev/null 2>&1 || true
    fi

    if [ -f "$INSTALL_BIN" ]; then
        rm -f "$INSTALL_BIN"
        ok "Удалён бинарник ${INSTALL_BIN}."
    fi

    if [ -f "$ENV_FILE" ]; then
        rm -f "$ENV_FILE"
        ok "Удалена конфигурация ${ENV_FILE}."
    fi

    if [ -f "$CADDY_MARKER" ] && [ -f "$CADDY_BIN" ]; then
        rm -f "$CADDY_BIN"
        ok "Удалён установленный скриптом бинарник ${CADDY_BIN}."
    fi

    if [ -d "$CADDY_DIR" ]; then
        rm -rf "$CADDY_DIR"
        ok "Удалена директория ${CADDY_DIR}."
    fi

    echo ""
    ok "ducke-signal полностью удалён."
    info "Если вы вручную правили /etc/caddy/Caddyfile или Nginx, удалите блок сайта оттуда самостоятельно."
    info "Системного пользователя ${SERVICE_USER} можно оставить или удалить командой: userdel ${SERVICE_USER}"
}

# ------------------------------------------------------------------------------
# Установка минимальных системных зависимостей
# ------------------------------------------------------------------------------
install_packages() {
    local pkgs=("$@")
    if [ "${#pkgs[@]}" -eq 0 ]; then
        return 0
    fi
    info "Устанавливаю недостающие пакеты: ${pkgs[*]}..."
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq >/dev/null
        apt-get install -y -qq "${pkgs[@]}" >/dev/null
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y -q "${pkgs[@]}" >/dev/null
    elif command -v yum >/dev/null 2>&1; then
        yum install -y -q "${pkgs[@]}" >/dev/null
    elif command -v pacman >/dev/null 2>&1; then
        pacman -Sy --noconfirm --needed "${pkgs[@]}" >/dev/null
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache "${pkgs[@]}" >/dev/null
    elif command -v zypper >/dev/null 2>&1; then
        zypper --non-interactive install -y "${pkgs[@]}" >/dev/null
    else
        err "Не найден поддерживаемый пакетный менеджер. Установите вручную: ${pkgs[*]}"
        exit 1
    fi
}

ensure_prereqs() {
    step "Проверка системных утилит"
    local missing=()
    command -v curl >/dev/null 2>&1 || missing+=(curl)
    command -v tar >/dev/null 2>&1 || missing+=(tar)
    command -v gzip >/dev/null 2>&1 || missing+=(gzip)
    command -v openssl >/dev/null 2>&1 || missing+=(openssl)
    if [ -n "$REPO_URL" ] && ! command -v git >/dev/null 2>&1; then
        missing+=(git)
    fi

    if [ ! -f /etc/ssl/certs/ca-certificates.crt ] && [ ! -f /etc/pki/tls/certs/ca-bundle.crt ]; then
        missing+=(ca-certificates)
    fi

    if [ "${#missing[@]}" -gt 0 ]; then
        install_packages "${missing[@]}"
        ok "Зависимости установлены."
    else
        ok "Все базовые утилиты уже доступны."
    fi
}

# ------------------------------------------------------------------------------
# Скачивание исходников
# ------------------------------------------------------------------------------
fetch_source() {
    step "Получение исходного кода"
    SRC_DIR="${BUILD_DIR}/src"

    if [ -n "$LOCAL_SRC" ]; then
        if [ ! -f "${LOCAL_SRC}/go.mod" ] || [ ! -f "${LOCAL_SRC}/cmd/ducke-signal/main.go" ]; then
            err "В директории '${LOCAL_SRC}' не найдены go.mod или cmd/ducke-signal/main.go."
            exit 1
        fi
        mkdir -p "$SRC_DIR"
        cp -a "${LOCAL_SRC}/." "$SRC_DIR/"
        ok "Используются локальные исходники: ${LOCAL_SRC}"
        return 0
    fi

    if [ -n "$REPO_URL" ]; then
        info "Клонирую ${REPO_URL} (ветка/тег: ${REPO_REF})..."
        git clone --depth 1 --branch "$REPO_REF" "$REPO_URL" "$SRC_DIR"
        ok "Репозиторий клонирован."
        return 0
    fi

    local archive="${BUILD_DIR}/ducke-src.tar.gz"
    local head_url="https://github.com/${REPO_OWNER}/${REPO_NAME}/archive/refs/heads/${REPO_REF}.tar.gz"
    local tag_url="https://github.com/${REPO_OWNER}/${REPO_NAME}/archive/refs/tags/${REPO_REF}.tar.gz"

    info "Скачиваю архив ${REPO_OWNER}/${REPO_NAME}@${REPO_REF}..."
    if ! curl -fSL --retry 3 --retry-delay 2 -o "$archive" "$head_url" 2>/dev/null; then
        info "Не найдено как ветка, пробую как тег..."
        if ! curl -fSL --retry 3 --retry-delay 2 -o "$archive" "$tag_url"; then
            err "Не удалось скачать исходники по ссылкам:"
            echo "  - $head_url" >&2
            echo "  - $tag_url" >&2
            exit 1
        fi
    fi

    mkdir -p "$SRC_DIR"
    tar -xzf "$archive" -C "$SRC_DIR" --strip-components=1
    rm -f "$archive"

    if [ ! -f "${SRC_DIR}/go.mod" ] || [ ! -f "${SRC_DIR}/cmd/ducke-signal/main.go" ]; then
        err "Скачанный архив не содержит go.mod или cmd/ducke-signal/main.go."
        exit 1
    fi
    ok "Исходники успешно скачаны."
}

# ------------------------------------------------------------------------------
# Автоматическая подготовка Go и сборка
# ------------------------------------------------------------------------------
parse_required_go_version() {
    local gomod="$1"
    local ver=""
    ver="$(awk '/^toolchain[[:space:]]+go[0-9]/{print $2; exit}' "$gomod" | sed 's/^go//')"
    if [ -z "$ver" ]; then
        ver="$(awk '/^go[[:space:]]+[0-9]/{print $2; exit}' "$gomod")"
    fi
    if [ -z "$ver" ]; then
        ver="1.26.0"
    fi
    if [[ "$ver" =~ ^[0-9]+\.[0-9]+$ ]]; then
        ver="${ver}.0"
    fi
    printf "%s" "$ver"
}

version_ge() {
    # Возвращает 0 если $1 >= $2
    local v1="$1"
    local v2="$2"
    [ "$(printf '%s\n%s\n' "$v2" "$v1" | sort -V | head -n1)" = "$v2" ]
}

ensure_go() {
    local req_ver
    req_ver="$(parse_required_go_version "${SRC_DIR}/go.mod")"
    local candidate=""
    if command -v go >/dev/null 2>&1; then
        candidate="$(command -v go)"
    elif [ -x /usr/local/go/bin/go ]; then
        candidate="/usr/local/go/bin/go"
    fi

    if [ -n "$candidate" ]; then
        local cur_ver
        cur_ver="$("$candidate" version 2>/dev/null | awk '{print $3}' | sed 's/^go//')"
        if [ -n "$cur_ver" ] && version_ge "$cur_ver" "$req_ver"; then
            GO_BIN="$candidate"
            ok "Найден подходящий Go ${cur_ver} (требуется >= ${req_ver})."
            return 0
        fi
        info "Системный Go ${cur_ver:-неизвестен} устарел (требуется >= ${req_ver})."
    else
        info "Go не найден. Скачиваю временный Go toolchain..."
    fi

    local go_archive="${BUILD_DIR}/go.tar.gz"
    local go_url="https://go.dev/dl/go${req_ver}.linux-${GO_ARCH}.tar.gz"
    info "Скачиваю ${go_url}..."
    if ! curl -fSL --retry 3 --retry-delay 2 -o "$go_archive" "$go_url" 2>/dev/null; then
        local latest_go
        latest_go="$(curl -fsSL --max-time 10 "https://go.dev/VERSION?m=text" 2>/dev/null | head -n1 | tr -d '[:space:]' || true)"
        if [ -z "$latest_go" ]; then
            err "Не удалось скачать Go ${req_ver} и определить последнюю версию Go."
            exit 1
        fi
        go_url="https://go.dev/dl/${latest_go}.linux-${GO_ARCH}.tar.gz"
        info "Переключаюсь на актуальный релиз: ${go_url}..."
        curl -fSL --retry 3 --retry-delay 2 -o "$go_archive" "$go_url"
    fi

    tar -xzf "$go_archive" -C "$BUILD_DIR"
    rm -f "$go_archive"
    GO_BIN="${BUILD_DIR}/go/bin/go"

    if [ ! -x "$GO_BIN" ]; then
        err "Не удалось распаковать Go toolchain."
        exit 1
    fi
    local dl_ver
    dl_ver="$("$GO_BIN" version | awk '{print $3}')"
    ok "Подготовлен временный ${dl_ver} (будет удалён после сборки)."
}

build_binary() {
    step "Сборка статического бинарника ducke-signal (linux/${GO_ARCH})"
    ensure_go

    info "Компиляция ./cmd/ducke-signal (CGO_ENABLED=0)..."
    (
        cd "$SRC_DIR"
        CGO_ENABLED=0 GOOS=linux GOARCH="$GO_ARCH" \
            GOPATH="${BUILD_DIR}/gopath" \
            GOCACHE="${BUILD_DIR}/gocache" \
            GOMODCACHE="${BUILD_DIR}/gomodcache" \
            GOTOOLCHAIN=auto \
            "$GO_BIN" build -trimpath -ldflags="-s -w" -o "${BUILD_DIR}/ducke-signal" ./cmd/ducke-signal
    )

    if [ ! -s "${BUILD_DIR}/ducke-signal" ]; then
        err "Бинарник не был создан."
        exit 1
    fi

    "${BUILD_DIR}/ducke-signal" --help >/dev/null 2>&1 || true
    local bin_size
    bin_size="$(du -h "${BUILD_DIR}/ducke-signal" | awk '{print $1}')"
    ok "Бинарник успешно собран (${bin_size})."
}

# ------------------------------------------------------------------------------
# Интерактивная настройка (минимум вопросов)
# ------------------------------------------------------------------------------
configure_settings() {
    step "Настройка параметров"

    if [ -z "$PUBLIC_IP" ]; then
        PUBLIC_IP="$(detect_public_ip || true)"
        if [ -n "$PUBLIC_IP" ]; then
            info "Определён публичный IPv4: ${PUBLIC_IP}"
        else
            warn "Не удалось автоматически определить публичный IPv4."
        fi
    else
        if ! is_valid_ipv4 "$PUBLIC_IP"; then
            err "Некорректный IPv4-адрес: ${PUBLIC_IP}"
            exit 1
        fi
    fi

    if [ -n "$DOMAIN" ]; then
        DOMAIN="$(normalize_domain "$DOMAIN")"
        if ! is_valid_domain "$DOMAIN"; then
            err "Некорректный домен: ${DOMAIN}"
            exit 1
        fi
    elif has_tty; then
        local entered_domain
        entered_domain="$(ask_prompt "Домен для авто-HTTPS/WSS (Enter — пропустить и работать по IP)" "")"
        if [ -n "$entered_domain" ]; then
            entered_domain="$(normalize_domain "$entered_domain")"
            if ! is_valid_domain "$entered_domain"; then
                err "Некорректный домен: ${entered_domain}"
                exit 1
            fi
            DOMAIN="$entered_domain"
        fi
    fi

    if [ -z "$DOMAIN" ] && [ "$PORT_EXPLICIT" -eq 0 ] && has_tty; then
        LISTEN_PORT="$(ask_prompt "Порт HTTP/WebSocket сервера" "$LISTEN_PORT")"
    fi
    if ! is_valid_port "$LISTEN_PORT"; then
        err "Некорректный порт: ${LISTEN_PORT} (допустимо 1..65535)"
        exit 1
    fi

    if [ -z "$ENABLE_TURN" ]; then
        if has_tty; then
            if ask_yes_no "Включить встроенный TURN-релей (только текст при Symmetric NAT, 32 КБ/с)?" "n"; then
                ENABLE_TURN="true"
            else
                ENABLE_TURN="false"
            fi
        else
            ENABLE_TURN="false"
        fi
    fi

    if [ "$ENABLE_TURN" = "true" ]; then
        if [ -z "$PUBLIC_IP" ] && has_tty; then
            PUBLIC_IP="$(ask_prompt "Укажите публичный IPv4 сервера (обязательно для TURN)" "")"
        fi
        if [ -z "$PUBLIC_IP" ] || ! is_valid_ipv4 "$PUBLIC_IP"; then
            err "Для встроенного TURN требуется корректный публичный IPv4 (--public-ip <ip>)."
            exit 1
        fi
        TURN_SECRET="$(generate_secret)"
    else
        TURN_SECRET=""
    fi

    TURN_REALM="${DOMAIN:-ducke.local}"
}

# ------------------------------------------------------------------------------
# Пользователь, бинарник, конфиг и systemd
# ------------------------------------------------------------------------------
ensure_service_user() {
    if id "$SERVICE_USER" >/dev/null 2>&1; then
        return 0
    fi
    if command -v useradd >/dev/null 2>&1; then
        local nologin="/usr/sbin/nologin"
        [ -x "$nologin" ] || nologin="/sbin/nologin"
        [ -x "$nologin" ] || nologin="/bin/false"
        useradd --system --no-create-home --shell "$nologin" "$SERVICE_USER"
    elif command -v adduser >/dev/null 2>&1; then
        adduser -S -D -H -s /sbin/nologin "$SERVICE_USER" 2>/dev/null || adduser -S -D -H "$SERVICE_USER"
    else
        err "Не удалось создать системного пользователя ${SERVICE_USER} (нет useradd/adduser)."
        exit 1
    fi
    ok "Создан системный пользователь ${SERVICE_USER}."
}

install_binary() {
    if [ "$SYSTEMD_ACTIVE" -eq 1 ] && systemctl is-active --quiet "$SERVICE_NAME" 2>/dev/null; then
        systemctl stop "$SERVICE_NAME"
    fi
    install -m 0755 "${BUILD_DIR}/ducke-signal" "$INSTALL_BIN"
    ok "Бинарник установлен в ${INSTALL_BIN}."
}

write_env_and_service() {
    local listen_addr=":${LISTEN_PORT}"
    if [ -n "$DOMAIN" ]; then
        listen_addr="127.0.0.1:${LISTEN_PORT}"
    fi

    umask 027
    cat > "$ENV_FILE" <<EOF
# Конфигурация сигнального сервера ducke-signal
SIGNAL_LISTEN=${listen_addr}
SIGNAL_PUBLIC_IP=${PUBLIC_IP}
SIGNAL_ENABLE_STUN=true
SIGNAL_ENABLE_TURN=${ENABLE_TURN}
SIGNAL_TURN_PORT=${TURN_PORT}
SIGNAL_TURN_SECRET=${TURN_SECRET}
SIGNAL_TURN_REALM=${TURN_REALM}
SIGNAL_TURN_MIN_PORT=${TURN_MIN_PORT}
SIGNAL_TURN_MAX_PORT=${TURN_MAX_PORT}
SIGNAL_TURN_MAX_KBPS=${TURN_MAX_KBPS}
SIGNAL_MAX_PEERS=${MAX_PEERS}
SIGNAL_ALLOW_PUBLIC_DIR=${ALLOW_PUBLIC_DIR}
EOF
    chown "root:${SERVICE_USER}" "$ENV_FILE"
    chmod 0640 "$ENV_FILE"
    ok "Конфигурация сохранена в ${ENV_FILE}."

    if [ "$SYSTEMD_ACTIVE" -ne 1 ]; then
        warn "systemd не обнаружен — автозапуск сервиса пропущен."
        info "Запустить вручную можно командой:"
        echo "  set -a && source ${ENV_FILE} && set +a && ${INSTALL_BIN}"
        return 0
    fi

    cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=Ducke P2P Signaling Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
EnvironmentFile=${ENV_FILE}
ExecStart=${INSTALL_BIN}
Restart=always
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
    chmod 0644 "$SERVICE_FILE"
    systemctl daemon-reload
    systemctl enable --now "$SERVICE_NAME" >/dev/null
    ok "Сервис ${SERVICE_NAME} запущен и добавлен в автозагрузку."
}

# ------------------------------------------------------------------------------
# Автоматический HTTPS/WSS через Caddy
# ------------------------------------------------------------------------------
setup_caddy() {
    if [ -z "$DOMAIN" ] || [ "$SYSTEMD_ACTIVE" -ne 1 ]; then
        return 0
    fi

    step "Настройка автоматического HTTPS/WSS для ${DOMAIN}"

    # Случай A: уже стоит системный Caddy
    if systemctl list-unit-files caddy.service >/dev/null 2>&1 && [ -f /etc/caddy/Caddyfile ]; then
        if grep -Fq "$DOMAIN" /etc/caddy/Caddyfile; then
            info "Домен ${DOMAIN} уже присутствует в /etc/caddy/Caddyfile — оставляю без изменений."
            CADDY_MODE="existing"
            CADDY_CONFIGURED=1
            return 0
        fi
        local backup="/etc/caddy/Caddyfile.bak.$(date +%Y%m%d%H%M%S)"
        cp -a /etc/caddy/Caddyfile "$backup"
        info "Создана резервная копия ${backup}."
        cat >> /etc/caddy/Caddyfile <<EOF

# ducke-signal-start
${DOMAIN} {
    reverse_proxy 127.0.0.1:${LISTEN_PORT}
}
# ducke-signal-end
EOF
        if command -v caddy >/dev/null 2>&1 && ! caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1; then
            warn "Проверка /etc/caddy/Caddyfile не прошла — откатываю изменения."
            mv -f "$backup" /etc/caddy/Caddyfile
            CADDY_MODE="failed"
            return 0
        fi
        if systemctl reload caddy >/dev/null 2>&1 || systemctl restart caddy >/dev/null 2>&1; then
            ok "Добавлен блок ${DOMAIN} в существующий Caddy."
            CADDY_MODE="existing"
            CADDY_CONFIGURED=1
        else
            warn "Не удалось перезагрузить системный caddy."
            CADDY_MODE="failed"
        fi
        return 0
    fi

    # Случай B: порты 80/443 заняты другим веб-сервером (Nginx/Apache и т.п.)
    if port_in_use 80 || port_in_use 443; then
        warn "Порты 80 или 443 уже заняты другим веб-сервером. Чтобы ничего не сломать, Caddy не установлен."
        echo "Добавьте reverse-proxy на http://127.0.0.1:${LISTEN_PORT} в ваш веб-сервер (см. deploy/signal/nginx.conf):"
        cat <<EOF
  location /ws {
      proxy_pass http://127.0.0.1:${LISTEN_PORT};
      proxy_http_version 1.1;
      proxy_set_header Upgrade \$http_upgrade;
      proxy_set_header Connection "upgrade";
      proxy_set_header Host \$host;
      proxy_read_timeout 3600s;
      proxy_send_timeout 3600s;
  }
  location /healthz {
      proxy_pass http://127.0.0.1:${LISTEN_PORT};
  }
EOF
        CADDY_MODE="skipped_busy"
        return 0
    fi

    # Случай C: порты свободны — скачиваем официальный статический Caddy
    info "Получаю ссылку на актуальный релиз Caddy (linux_${GO_ARCH})..."
    local caddy_tag
    caddy_tag="$(curl -fsSL --max-time 15 "https://api.github.com/repos/caddyserver/caddy/releases/latest" \
        | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1 || true)"
    if [ -z "$caddy_tag" ]; then
        warn "Не удалось получить версию Caddy с GitHub API. Настройте TLS вручную или перезапустите установщик позже."
        CADDY_MODE="failed"
        return 0
    fi

    local caddy_ver="${caddy_tag#v}"
    local caddy_tar="${BUILD_DIR}/caddy.tar.gz"
    local caddy_url="https://github.com/caddyserver/caddy/releases/download/${caddy_tag}/caddy_${caddy_ver}_linux_${GO_ARCH}.tar.gz"

    info "Скачиваю Caddy ${caddy_tag}..."
    if ! curl -fSL --retry 3 --retry-delay 2 -o "$caddy_tar" "$caddy_url"; then
        warn "Не удалось скачать Caddy с ${caddy_url}."
        CADDY_MODE="failed"
        return 0
    fi

    local caddy_extract="${BUILD_DIR}/caddy_pkg"
    mkdir -p "$caddy_extract"
    tar -xzf "$caddy_tar" -C "$caddy_extract" caddy
    rm -f "$caddy_tar"
    install -m 0755 "${caddy_extract}/caddy" "$CADDY_BIN"

    mkdir -p "$CADDY_DIR"
    touch "$CADDY_MARKER"
    cat > "$CADDY_FILE" <<EOF
${DOMAIN} {
    reverse_proxy 127.0.0.1:${LISTEN_PORT}
}
EOF
    chmod 0644 "$CADDY_FILE"

    cat > "$CADDY_SERVICE_FILE" <<EOF
[Unit]
Description=Caddy Reverse Proxy for Ducke Signaling Server
After=network-online.target ${SERVICE_NAME}.service
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
Environment=XDG_DATA_HOME=/var/lib/ducke-caddy
Environment=XDG_CONFIG_HOME=/var/lib/ducke-caddy/config
StateDirectory=ducke-caddy
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ExecStart=${CADDY_BIN} run --config ${CADDY_FILE} --adapter caddyfile
ExecReload=${CADDY_BIN} reload --config ${CADDY_FILE} --adapter caddyfile
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
    chmod 0644 "$CADDY_SERVICE_FILE"
    systemctl daemon-reload
    systemctl enable --now ducke-caddy >/dev/null
    ok "Caddy запущен и автоматически выпустит TLS-сертификат для ${DOMAIN}."
    CADDY_MODE="managed"
    CADDY_CONFIGURED=1
}

# ------------------------------------------------------------------------------
# Файервол (неразрушающий — только если уже активен)
# ------------------------------------------------------------------------------
configure_firewall() {
    local ufw_active=0
    local firewalld_active=0

    if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
        ufw_active=1
    fi
    if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
        firewalld_active=1
    fi

    if [ "$ufw_active" -eq 0 ] && [ "$firewalld_active" -eq 0 ]; then
        return 0
    fi

    step "Открытие портов в активном файерволе"

    if [ "$ufw_active" -eq 1 ]; then
        if [ -n "$DOMAIN" ]; then
            ufw allow 80/tcp >/dev/null
            ufw allow 443/tcp >/dev/null
            info "ufw: открыты 80/tcp, 443/tcp"
        else
            ufw allow "${LISTEN_PORT}/tcp" >/dev/null
            info "ufw: открыт ${LISTEN_PORT}/tcp"
        fi
        if [ -n "$PUBLIC_IP" ] || [ "$ENABLE_TURN" = "true" ]; then
            ufw allow "${TURN_PORT}/udp" >/dev/null
            info "ufw: открыт ${TURN_PORT}/udp (STUN/TURN)"
        fi
        if [ "$ENABLE_TURN" = "true" ]; then
            ufw allow "${TURN_MIN_PORT}:${TURN_MAX_PORT}/udp" >/dev/null
            info "ufw: открыт ${TURN_MIN_PORT}:${TURN_MAX_PORT}/udp (TURN relay)"
        fi
    fi

    if [ "$firewalld_active" -eq 1 ]; then
        if [ -n "$DOMAIN" ]; then
            firewall-cmd --permanent --add-port=80/tcp >/dev/null
            firewall-cmd --permanent --add-port=443/tcp >/dev/null
            info "firewalld: открыты 80/tcp, 443/tcp"
        else
            firewall-cmd --permanent --add-port="${LISTEN_PORT}/tcp" >/dev/null
            info "firewalld: открыт ${LISTEN_PORT}/tcp"
        fi
        if [ -n "$PUBLIC_IP" ] || [ "$ENABLE_TURN" = "true" ]; then
            firewall-cmd --permanent --add-port="${TURN_PORT}/udp" >/dev/null
            info "firewalld: открыт ${TURN_PORT}/udp (STUN/TURN)"
        fi
        if [ "$ENABLE_TURN" = "true" ]; then
            firewall-cmd --permanent --add-port="${TURN_MIN_PORT}-${TURN_MAX_PORT}/udp" >/dev/null
            info "firewalld: открыт ${TURN_MIN_PORT}-${TURN_MAX_PORT}/udp (TURN relay)"
        fi
        firewall-cmd --reload >/dev/null
    fi
}

# ------------------------------------------------------------------------------
# Самопроверка healthz
# ------------------------------------------------------------------------------
healthcheck() {
    local port="$1"
    local url="http://127.0.0.1:${port}/healthz"
    local i resp=""
    for i in 1 2 3 4 5 6 7 8 9 10; do
        resp="$(curl -fsS --max-time 2 "$url" 2>/dev/null || true)"
        if echo "$resp" | grep -q '"status":"ok"'; then
            ok "Локальная проверка ${url} прошла успешно."
            return 0
        fi
        sleep 1
    done
    warn "Сервис не ответил на ${url} за 10 секунд. Проверьте логи: journalctl -u ${SERVICE_NAME} -n 50"
    return 1
}

read_port_from_env() {
    local listen=""
    if [ -f "$ENV_FILE" ]; then
        listen="$(grep -E '^SIGNAL_LISTEN=' "$ENV_FILE" | head -n1 | cut -d= -f2- | tr -d '"' || true)"
    fi
    if [ -n "$listen" ]; then
        printf "%s" "${listen##*:}"
    else
        printf "%s" "$LISTEN_PORT"
    fi
}

# ------------------------------------------------------------------------------
# Основной сценарий
# ------------------------------------------------------------------------------
main() {
    preflight

    if [ "$MODE" = "uninstall" ]; then
        do_uninstall
        exit 0
    fi

    BUILD_DIR="$(mktemp -d /tmp/ducke-signal-build.XXXXXX)"

    ensure_prereqs
    fetch_source
    build_binary

    if [ "$MODE" = "update" ]; then
        step "Обновление установленного ducke-signal"
        install_binary
        if [ "$SYSTEMD_ACTIVE" -eq 1 ] && [ -f "$SERVICE_FILE" ]; then
            systemctl restart "$SERVICE_NAME"
            ok "Сервис ${SERVICE_NAME} перезапущен."
            local cur_port
            cur_port="$(read_port_from_env)"
            healthcheck "$cur_port" || true
        else
            info "systemd-сервис не найден — обновлён только файл ${INSTALL_BIN}."
        fi
        echo ""
        ok "Обновление завершено."
        exit 0
    fi

    configure_settings
    ensure_service_user
    step "Установка сервиса"
    install_binary
    write_env_and_service
    setup_caddy
    configure_firewall

    step "Проверка работоспособности"
    if [ "$SYSTEMD_ACTIVE" -eq 1 ]; then
        healthcheck "$LISTEN_PORT" || true
    fi

    local connect_url=""
    local health_url=""
    if [ -n "$DOMAIN" ]; then
        connect_url="wss://${DOMAIN}/ws"
        health_url="https://${DOMAIN}/healthz"
        if [ "$CADDY_CONFIGURED" -eq 1 ]; then
            sleep 2
            if curl -fsS --max-time 6 "$health_url" >/dev/null 2>&1; then
                ok "Внешняя проверка ${health_url} прошла успешно!"
            else
                info "TLS-сертификат ещё выпускается (или DNS-запись ещё не обновилась). Повторите проверку чуть позже: curl ${health_url}"
            fi
        fi
    else
        connect_url="ws://${PUBLIC_IP:-<IP_СЕРВЕРА>}:${LISTEN_PORT}/ws"
        health_url="http://${PUBLIC_IP:-<IP_СЕРВЕРА>}:${LISTEN_PORT}/healthz"
    fi

    echo ""
    printf "%s=================================================================%s\n" "$C_GREEN" "$C_RESET"
    printf "%s  Ducke Signaling Server успешно установлен!%s\n" "$C_BOLD$C_GREEN" "$C_RESET"
    printf "%s=================================================================%s\n" "$C_GREEN" "$C_RESET"
    echo ""
    printf "  %sАдрес для клиента Ducke:%s  %s\n" "$C_BOLD" "$C_RESET" "$connect_url"
    printf "  %sПроверка статуса:%s         %s\n" "$C_BOLD" "$C_RESET" "$health_url"
    printf "  %sФайл конфигурации:%s        %s\n" "$C_BOLD" "$C_RESET" "$ENV_FILE"
    printf "  %sВстроенный TURN:%s          %s\n" "$C_BOLD" "$C_RESET" "$ENABLE_TURN"
    if [ -n "$DOMAIN" ]; then
        echo ""
        printf "  %sНе забудьте:%s A-запись %s должна указывать на %s\n" "$C_YELLOW" "$C_RESET" "$DOMAIN" "${PUBLIC_IP:-IP этого VPS}"
    fi
    echo ""
    printf "  %sПорты (если есть файервол в панели VPS):%s\n" "$C_BOLD" "$C_RESET"
    if [ -n "$DOMAIN" ]; then
        echo "    - TCP 80, 443 (HTTP/HTTPS + WSS)"
    else
        echo "    - TCP ${LISTEN_PORT} (HTTP/WebSocket)"
    fi
    if [ -n "$PUBLIC_IP" ] || [ "$ENABLE_TURN" = "true" ]; then
        echo "    - UDP ${TURN_PORT} (STUN/TURN)"
    fi
    if [ "$ENABLE_TURN" = "true" ]; then
        echo "    - UDP ${TURN_MIN_PORT}-${TURN_MAX_PORT} (TURN relay)"
    fi
    echo ""
    printf "  %sПолезные команды:%s\n" "$C_BOLD" "$C_RESET"
    echo "    Статус:     systemctl status ${SERVICE_NAME}"
    echo "    Логи:       journalctl -u ${SERVICE_NAME} -f"
    echo "    Перезапуск: systemctl restart ${SERVICE_NAME}"
    echo "    Обновить:   curl -fsSL https://raw.githubusercontent.com/${REPO_OWNER}/${REPO_NAME}/main/deploy/signal/install.sh | sudo bash -s -- --update"
    echo "    Удалить:    curl -fsSL https://raw.githubusercontent.com/${REPO_OWNER}/${REPO_NAME}/main/deploy/signal/install.sh | sudo bash -s -- --uninstall"
    echo ""
    echo "  Подключение в Ducke: Настройки -> Сообщество -> Сигнальные серверы -> вставить адрес -> «Тест» -> «Сохранить»."
    echo ""
}

main
