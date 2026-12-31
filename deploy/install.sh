#!/bin/sh
# Установка и запуск newyear-tree в веб-режиме как systemd-сервиса.
#
# Локально:      sudo ./deploy/install.sh
# Через curl:    curl -fsSL https://raw.githubusercontent.com/karamush/nytree/main/deploy/install.sh | sudo sh
# С параметрами: curl -fsSL ... | sudo sh -s -- -a localhost:64765 -m 'secret-2027'
#
# Скрипт написан на POSIX sh, чтобы работать и под dash/busybox sh.
set -eu

SERVICE_NAME="nytree"
APP_USER="nytree"
APP_GROUP=""
APP_DIR="/home/nytree/app"
LISTEN_ADDR="localhost:64765"
MOD_KEY=""
BINARY=""
ASSUME_YES=0
FORCE=0
EXTRA_FLAGS=""

USER_SET=0
GROUP_SET=0
ADDR_SET=0
DIR_SET=0
MODKEY_SET=0
EXTRA_SET=0

REPO_URL="https://github.com/karamush/nytree"

# Флаги, которые установщик добавляет сервису по умолчанию. Пользовательские
# флаги (после --) идут следом и могут переопределить эти значения.
DEFAULT_APP_FLAGS='-title "Новогодняя ёлка от karamush" -text "С праздничком! СЧАСТЬЯ, ЗДОРОВЬЯ :D" -countdown'

die() {
  printf 'Ошибка: %s\n' "$*" >&2
  exit 1
}

TMP_DIR=""
restore_tty() {
  if command -v stty >/dev/null 2>&1 && ( : </dev/tty ) 2>/dev/null; then
    stty echo </dev/tty 2>/dev/null || true
  fi
}
cleanup() {
  restore_tty
  if [ -n "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}
trap cleanup EXIT HUP INT TERM

usage() {
  cat <<EOF
Использование: sudo $0 [опции]
   или:        curl -fsSL $REPO_URL/raw/main/deploy/install.sh | sudo sh -s -- [опции]

Устанавливает newyear-tree в веб-режиме как systemd-сервис:
создаёт системного пользователя и группу, каталог приложения, ставит бинарник
(из локального репозитория или из последнего GitHub Release), unit-файл,
включает и запускает сервис. В интерактивном терминале спрашивает параметры
(Enter — оставить текущее значение).

По умолчанию сервис запускается с флагами:
  $DEFAULT_APP_FLAGS
и случайно сгенерированным ключом модерации.

Параметры предыдущей установки сохраняются в <каталог приложения>/install.conf
и подхватываются при повторном запуске; явно переданные опции их переопределяют.

Опции:
  -b, --binary PATH   путь к готовому бинарнику newyear-tree
                      (по умолчанию: из репозитория, сборка через go или
                      скачивание последнего релиза с GitHub)
  -a, --addr ADDR     адрес прослушивания (по умолчанию: localhost:64765)
  -m, --mod-key KEY   ключ модерации чата; по умолчанию генерируется случайный,
                      'auto' — сгенерировать новый, '' (пусто) — выключить
                      (допустимы латинские буквы, цифры и . _ ~ + = / -)
  -u, --user NAME     системный пользователь сервиса (по умолчанию: nytree)
  -g, --group NAME    группа сервиса (по умолчанию совпадает с пользователем)
  -d, --dir PATH      каталог приложения (по умолчанию: /home/nytree/app)
  -y, --yes           не задавать вопросов (использовать флаги и умолчания)
  -f, --force         переустановить бинарник, даже если версия уже последняя
  -h, --help          показать эту справку
  --                  все оставшиеся аргументы передать newyear-tree как доп.
                      флаги (например: -- -text "С Новым годом!" -fireworks);
                      они идут после флагов по умолчанию (переопределяют их)
                      и сохраняются для следующих запусков. '--' без аргументов
                      очищает сохранённые доп. флаги.

Примеры:
  sudo ./deploy/install.sh
  curl -fsSL $REPO_URL/raw/main/deploy/install.sh | sudo sh
  curl -fsSL $REPO_URL/raw/main/deploy/install.sh | sudo sh -s -- -y -a localhost:64765 -m auto
  curl -fsSL $REPO_URL/raw/main/deploy/install.sh | sudo sh -s -- -y -- -text "С Новым годом!" -countdown -fireworks
EOF
}

# Справку показываем без запроса прав root (но не трогаем аргументы после --).
for arg in "$@"; do
  case "$arg" in
    --) break ;;
    -h|--help) usage; exit 0 ;;
  esac
done

is_valid() {
  printf '%s' "$1" | grep -Eq "$2"
}

validate_values() {
  is_valid "$APP_USER" '^[a-z_][a-z0-9_-]*$' || die "недопустимое имя пользователя: $APP_USER"
  is_valid "$APP_GROUP" '^[a-z_][a-z0-9_-]*$' || die "недопустимое имя группы: $APP_GROUP"
  is_valid "$APP_DIR" '^/[A-Za-z0-9._/~+-]+$' || die "недопустимый путь каталога: $APP_DIR"
  is_valid "$LISTEN_ADDR" '^(\[[0-9A-Fa-f:]+\]|[A-Za-z0-9._-]*):[0-9]{1,5}$' || die "недопустимый адрес: $LISTEN_ADDR (пример: localhost:64765)"
  if [ -n "$MOD_KEY" ] && [ "$MOD_KEY" != "auto" ] && ! is_valid "$MOD_KEY" '^[A-Za-z0-9._~+=/-]+$'; then
    die "недопустимые символы в mod-key (можно латинские буквы, цифры и . _ ~ + = / -)"
  fi
}

# Экранирует аргумент для строки ExecStart в systemd-юните.
unit_quote() {
  escaped=$(printf '%s' "$1" | sed -e 's/%/%%/g' -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e 's/\$/$$/g')
  case "$escaped" in
    ''|*[!A-Za-z0-9_@:,./+=~-]*) printf '"%s"' "$escaped" ;;
    *) printf '%s' "$escaped" ;;
  esac
}

# Разбираем аргументы до запроса прав root, чтобы ошибки в опциях были видны сразу.
while [ $# -gt 0 ]; do
  case "$1" in
    -b|--binary)
      [ $# -ge 2 ] && [ -n "$2" ] || die "опция $1 требует значение"
      BINARY="$2"; shift 2 ;;
    -a|--addr)
      [ $# -ge 2 ] && [ -n "$2" ] || die "опция $1 требует значение"
      LISTEN_ADDR="$2"; ADDR_SET=1; shift 2 ;;
    -m|--mod-key)
      [ $# -ge 2 ] || die "опция $1 требует значение"
      MOD_KEY="$2"; MODKEY_SET=1; shift 2 ;;
    -u|--user)
      [ $# -ge 2 ] && [ -n "$2" ] || die "опция $1 требует значение"
      APP_USER="$2"; USER_SET=1; shift 2 ;;
    -g|--group)
      [ $# -ge 2 ] && [ -n "$2" ] || die "опция $1 требует значение"
      APP_GROUP="$2"; GROUP_SET=1; shift 2 ;;
    -d|--dir)
      [ $# -ge 2 ] && [ -n "$2" ] || die "опция $1 требует значение"
      APP_DIR="$2"; DIR_SET=1; shift 2 ;;
    -y|--yes|--non-interactive)
      ASSUME_YES=1; shift ;;
    -f|--force)
      FORCE=1; shift ;;
    -h|--help)
      usage; exit 0 ;;
    --)
      shift
      EXTRA_SET=1
      EXTRA_FLAGS=""
      while [ $# -gt 0 ]; do
        piece="$(unit_quote "$1")"
        if [ -z "$EXTRA_FLAGS" ]; then
          EXTRA_FLAGS="$piece"
        else
          EXTRA_FLAGS="$EXTRA_FLAGS $piece"
        fi
        shift
      done
      ;;
    *)
      printf 'Неизвестная опция: %s\n' "$1" >&2
      usage >&2
      exit 2 ;;
  esac
done

if [ "$GROUP_SET" -eq 0 ]; then
  APP_GROUP="$APP_USER"
fi
validate_values

# Определяем, запущен ли скрипт из файла (а не из stdin через curl | sh).
SCRIPT_PATH=""
if [ -f "$0" ] && head -n 1 "$0" 2>/dev/null | grep -q '^#!'; then
  SCRIPT_PATH="$0"
fi

if [ "$(id -u)" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then
    if [ -n "$SCRIPT_PATH" ]; then
      printf 'Нужны права root — перезапускаю через sudo…\n' >&2
      if [ -x "$SCRIPT_PATH" ]; then
        exec sudo -- "$SCRIPT_PATH" "$@"
      else
        exec sudo -- sh "$SCRIPT_PATH" "$@"
      fi
    fi
    printf 'Нужны права root. Запустите через sudo:\n  curl -fsSL %s/raw/main/deploy/install.sh | sudo sh\n' "$REPO_URL" >&2
    exit 1
  fi
  die "запустите скрипт от root (через sudo)"
fi

# ---- Параметры предыдущей установки ----

STATE_FILE="$APP_DIR/install.conf"
saved_user=""
saved_group=""
saved_addr=""
saved_modkey=""
saved_modkey_present=0
saved_extra=""

if [ -f "$STATE_FILE" ]; then
  state_get() {
    sed -n "s/^$1=//p" "$STATE_FILE" | head -n 1
  }
  saved_user="$(state_get APP_USER)"
  saved_group="$(state_get APP_GROUP)"
  saved_addr="$(state_get LISTEN_ADDR)"
  if grep -q '^MOD_KEY=' "$STATE_FILE" 2>/dev/null; then
    saved_modkey_present=1
    saved_modkey="$(state_get MOD_KEY)"
  fi
  saved_extra="$(state_get EXTRA_FLAGS)"

  if [ "$USER_SET" -eq 0 ] && [ -n "$saved_user" ]; then
    APP_USER="$saved_user"
  fi
  if [ "$ADDR_SET" -eq 0 ] && [ -n "$saved_addr" ]; then
    LISTEN_ADDR="$saved_addr"
  fi
  if [ "$MODKEY_SET" -eq 0 ] && [ "$saved_modkey_present" -eq 1 ]; then
    MOD_KEY="$saved_modkey"
  fi
  if [ "$EXTRA_SET" -eq 0 ]; then
    EXTRA_FLAGS="$saved_extra"
  fi
fi

# ---- Интерактивные вопросы (через /dev/tty, чтобы работало при curl | sh) ----

generate_mod_key() {
  gen_key=""
  if [ -r /dev/urandom ] && command -v od >/dev/null 2>&1; then
    gen_key=$(od -An -tx1 -N8 /dev/urandom | tr -d ' \n')
  fi
  if [ -z "$gen_key" ]; then
    gen_key=$(date +%s | cksum | tr -cd '0-9' | cut -c1-12)
  fi
  printf '%s' "$gen_key"
}

ask() {
  # $1 — вопрос, $2 — значение по умолчанию; ответ возвращается в ASK_RESULT
  printf '%s [%s]: ' "$1" "$2" >/dev/tty
  if IFS= read -r ASK_RESULT </dev/tty; then :; else ASK_RESULT=""; fi
  if [ -z "$ASK_RESULT" ]; then
    ASK_RESULT="$2"
  fi
}

ask_mod_key() {
  current_key="$MOD_KEY"
  if [ -n "$current_key" ]; then
    printf 'Секретный ключ модерации (Enter — оставить текущий, - — выключить, auto — сгенерировать новый): ' >/dev/tty
  elif [ "$saved_modkey_present" -eq 1 ]; then
    printf 'Секретный ключ модерации (Enter — оставить без модерации, auto — сгенерировать): ' >/dev/tty
  else
    printf 'Секретный ключ модерации (Enter — сгенерировать ключ, - — без модерации): ' >/dev/tty
  fi
  if command -v stty >/dev/null 2>&1; then
    stty -echo </dev/tty 2>/dev/null || true
  fi
  if IFS= read -r answer_key </dev/tty; then :; else answer_key=""; fi
  if command -v stty >/dev/null 2>&1; then
    stty echo </dev/tty 2>/dev/null || true
  fi
  printf '\n' >/dev/tty
  if [ -z "$answer_key" ]; then
    if [ -n "$current_key" ]; then
      MOD_KEY="$current_key"
    elif [ "$saved_modkey_present" -eq 1 ]; then
      MOD_KEY=""
    else
      MOD_KEY="auto"
    fi
  elif [ "$answer_key" = "-" ]; then
    MOD_KEY=""
  else
    MOD_KEY="$answer_key"
  fi
}

if [ "$ASSUME_YES" -eq 0 ] && ( : </dev/tty ) 2>/dev/null; then
  printf 'Установка newyear-tree (веб-режим). Enter — оставить текущее значение.\n' >/dev/tty
  if [ "$ADDR_SET" -eq 0 ]; then
    ask "Адрес (host:port)" "$LISTEN_ADDR"
    LISTEN_ADDR="$ASK_RESULT"
  fi
  if [ "$USER_SET" -eq 0 ]; then
    ask "Пользователь сервиса" "$APP_USER"
    APP_USER="$ASK_RESULT"
  fi
  if [ "$GROUP_SET" -eq 0 ]; then
    group_default="$APP_USER"
    if [ "$USER_SET" -eq 0 ] && [ -n "$saved_group" ] && [ "$APP_USER" = "$saved_user" ]; then
      group_default="$saved_group"
    fi
    ask "Группа сервиса" "$group_default"
    APP_GROUP="$ASK_RESULT"
    GROUP_SET=1
  fi
  if [ "$DIR_SET" -eq 0 ]; then
    ask "Каталог приложения" "$APP_DIR"
    APP_DIR="$ASK_RESULT"
  fi
  if [ "$MODKEY_SET" -eq 0 ]; then
    ask_mod_key
    MODKEY_SET=1
  fi
fi

if [ "$GROUP_SET" -eq 0 ]; then
  if [ "$USER_SET" -eq 0 ] && [ -n "$saved_group" ] && [ -n "$saved_user" ] && [ "$APP_USER" = "$saved_user" ]; then
    APP_GROUP="$saved_group"
  else
    APP_GROUP="$APP_USER"
  fi
fi
# По умолчанию ключ модерации генерируется при первой установке; сохранённый
# ключ (в том числе пустой — сознательно выключенный) при обновлении остаётся.
if [ "$MODKEY_SET" -eq 0 ] && [ "$saved_modkey_present" -eq 0 ]; then
  MOD_KEY="auto"
fi
if [ "$MOD_KEY" = "auto" ]; then
  MOD_KEY="$(generate_mod_key)"
  [ -n "$MOD_KEY" ] || die "не удалось сгенерировать ключ модерации"
fi
validate_values

command -v systemctl >/dev/null 2>&1 || die "не найден systemctl (нужен systemd)"
command -v install >/dev/null 2>&1 || die "не найден install (coreutils)"

TMP_DIR="$(mktemp -d)"

# ---- Пользователь и группа ----

group_exists() {
  if command -v getent >/dev/null 2>&1; then
    getent group "$1" >/dev/null 2>&1
  else
    grep -q "^$1:" /etc/group 2>/dev/null
  fi
}

if ! group_exists "$APP_GROUP"; then
  command -v groupadd >/dev/null 2>&1 || die "не найден groupadd"
  groupadd --system "$APP_GROUP"
  printf '+ создана группа %s\n' "$APP_GROUP"
fi

if ! id -u "$APP_USER" >/dev/null 2>&1; then
  command -v useradd >/dev/null 2>&1 || die "не найден useradd"
  nologin="$(command -v nologin 2>/dev/null || printf '/usr/sbin/nologin')"
  app_home="$(dirname -- "$APP_DIR")"
  useradd --system --gid "$APP_GROUP" --home-dir "$app_home" --no-create-home --shell "$nologin" "$APP_USER"
  printf '+ создан пользователь %s (группа %s, домашний каталог %s)\n' "$APP_USER" "$APP_GROUP" "$app_home"
fi

install -d -o "$APP_USER" -g "$APP_GROUP" -m 0755 "$APP_DIR"
chown "$APP_USER:$APP_GROUP" "$APP_DIR"

# ---- Бинарник ----

fetch() {
  # $1 — URL, $2 — файл назначения
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 2 "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "нужен curl или wget"
  fi
}

fetch_stdout() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$1"
  else
    wget -qO- "$1"
  fi
}

latest_release_tag() {
  tag=""
  if command -v curl >/dev/null 2>&1; then
    eff_url=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$REPO_URL/releases/latest" 2>/dev/null || true)
    tag="${eff_url##*/}"
  fi
  case "$tag" in
    v[0-9]*) printf '%s' "$tag"; return ;;
  esac
  tag=$(fetch_stdout "https://api.github.com/repos/karamush/nytree/releases/latest" 2>/dev/null \
    | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true)
  printf '%s' "$tag"
}

download_release_binary() {
  command -v tar >/dev/null 2>&1 || die "не найден tar для распаковки релиза"

  os_name=$(uname -s | tr '[:upper:]' '[:lower:]')
  case "$os_name" in
    linux|darwin|openbsd) : ;;
    *) die "неподдерживаемая ОС: $os_name (релизы есть для linux, darwin, openbsd, windows)" ;;
  esac

  cpu="$(uname -m)"
  case "$cpu" in
    x86_64|amd64) arch="amd64" ;;
    i386|i486|i586|i686) arch="386" ;;
    aarch64|arm64) arch="arm64" ;;
    armv5*|armv6*|armv7*|arm) arch="arm" ;;
    mips) arch="mips" ;;
    *) die "неподдерживаемая архитектура: $cpu" ;;
  esac

  tag="$(latest_release_tag)"
  [ -n "$tag" ] || die "не удалось определить последний релиз на GitHub"
  ver="${tag#v}"
  asset="newyear-tree_${ver}_${os_name}_${arch}.tar.gz"
  base_url="$REPO_URL/releases/download/$tag"

  # Уже установлена последняя версия — бинарник не скачиваем и не трогаем.
  if [ "$FORCE" -eq 0 ] && [ -n "$installed_ver" ] && [ "$installed_ver" = "$ver" ] && [ -x "$TARGET_BIN" ]; then
    printf '+ установлена последняя версия %s — бинарник не обновляю\n' "$ver"
    BINARY="$TARGET_BIN"
    BIN_SKIPPED=1
    return 0
  fi
  if [ -n "$installed_ver" ] && [ "$installed_ver" != "$ver" ]; then
    printf '+ обновление бинарника: %s → %s\n' "$installed_ver" "$ver"
  fi

  printf '+ скачивание релиза %s (%s)…\n' "$tag" "$asset"
  fetch "$base_url/$asset" "$TMP_DIR/$asset" || die "не удалось скачать $base_url/$asset"

  if fetch "$base_url/checksums.txt" "$TMP_DIR/checksums.txt" 2>/dev/null; then
    if command -v sha256sum >/dev/null 2>&1; then
      if (cd "$TMP_DIR" && grep " $asset\$" checksums.txt | sha256sum -c - >/dev/null 2>&1); then
        printf '+ контрольная сумма совпала\n'
      else
        die "контрольная сумма $asset не совпала"
      fi
    elif command -v shasum >/dev/null 2>&1; then
      if (cd "$TMP_DIR" && grep " $asset\$" checksums.txt | shasum -a 256 -c - >/dev/null 2>&1); then
        printf '+ контрольная сумма совпала\n'
      else
        die "контрольная сумма $asset не совпала"
      fi
    else
      printf 'Внимание: нет sha256sum/shasum — контрольная сумма не проверена\n' >&2
    fi
  else
    printf 'Внимание: не удалось скачать checksums.txt — контрольная сумма не проверена\n' >&2
  fi

  tar -xzf "$TMP_DIR/$asset" -C "$TMP_DIR" || die "не удалось распаковать $asset"
  bin_path="$(find "$TMP_DIR" -type f -name newyear-tree | head -n 1)"
  [ -n "$bin_path" ] || die "в архиве не найден бинарник newyear-tree"
  BINARY="$bin_path"
}

TARGET_BIN="$APP_DIR/newyear-tree"
HISTORY_FILE="$APP_DIR/chat_history.jsonl"
BIN_SKIPPED=0

installed_ver=""
if [ -x "$TARGET_BIN" ]; then
  installed_ver=$("$TARGET_BIN" -version 2>/dev/null | sed -n 's/^newyear-tree \([^ ]*\).*/\1/p' | head -n 1 || true)
fi

if [ -z "$BINARY" ]; then
  # Локальный запуск из репозитория: готовый бинарник или сборка через go.
  repo_dir=""
  if [ -n "$SCRIPT_PATH" ]; then
    script_dir="$(CDPATH= cd -- "$(dirname -- "$SCRIPT_PATH")" && pwd)"
    if [ -f "$script_dir/../go.mod" ] && grep -q '^module github.com/karamush/nytree$' "$script_dir/../go.mod" 2>/dev/null; then
      repo_dir="$(CDPATH= cd -- "$script_dir/.." && pwd)"
    fi
  fi

  if [ -n "$repo_dir" ]; then
    if [ -f "$repo_dir/newyear-tree" ] && [ -x "$repo_dir/newyear-tree" ]; then
      BINARY="$repo_dir/newyear-tree"
    else
      go_bin="$(command -v go 2>/dev/null || true)"
      if [ -z "$go_bin" ] && [ -x /usr/local/go/bin/go ]; then
        go_bin=/usr/local/go/bin/go
      fi
      if [ -n "$go_bin" ]; then
        printf '+ сборка бинарника через %s build…\n' "$go_bin"
        (cd "$repo_dir" && "$go_bin" build -o "$repo_dir/newyear-tree" .)
        BINARY="$repo_dir/newyear-tree"
      fi
    fi
  fi

  if [ -z "$BINARY" ]; then
    download_release_binary
  fi
fi

[ -f "$BINARY" ] || die "бинарник не найден: $BINARY"

if [ -e "$TARGET_BIN" ] && [ "$BINARY" -ef "$TARGET_BIN" ] 2>/dev/null; then
  chown root:"$APP_GROUP" "$TARGET_BIN"
  chmod 0755 "$TARGET_BIN"
else
  install -o root -g "$APP_GROUP" -m 0755 "$BINARY" "$TARGET_BIN"
fi
if [ "$BIN_SKIPPED" -eq 1 ]; then
  printf '+ бинарник уже актуален: %s\n' "$TARGET_BIN"
else
  printf '+ бинарник установлен: %s\n' "$TARGET_BIN"
fi

if [ -f "$HISTORY_FILE" ]; then
  chown "$APP_USER:$APP_GROUP" "$HISTORY_FILE"
fi

# ---- Unit-файл ----

MOD_FLAG=""
if [ -n "$MOD_KEY" ]; then
  MOD_FLAG=" -mod-key $MOD_KEY"
fi
EXTRA_SUFFIX=""
if [ -n "$EXTRA_FLAGS" ]; then
  EXTRA_SUFFIX=" $EXTRA_FLAGS"
fi

cat > "$TMP_DIR/nytree.service" <<EOF
[Unit]
Description=New Year Tree (web)
Documentation=$REPO_URL
After=network.target

[Service]
Type=simple
User=$APP_USER
Group=$APP_GROUP
WorkingDirectory=$APP_DIR
ExecStart=$TARGET_BIN -web -addr $LISTEN_ADDR -history $HISTORY_FILE$MOD_FLAG $DEFAULT_APP_FLAGS$EXTRA_SUFFIX
Restart=on-failure
RestartSec=3

# Ограничение прав: /home доступен только на чтение, запись — лишь в каталог приложения.
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=read-only
ReadWritePaths=$APP_DIR

[Install]
WantedBy=multi-user.target
EOF

install -m 0644 "$TMP_DIR/nytree.service" "/etc/systemd/system/${SERVICE_NAME}.service"
printf '+ установлен /etc/systemd/system/%s.service\n' "$SERVICE_NAME"

# ---- Запуск сервиса ----

systemctl daemon-reload
systemctl enable "${SERVICE_NAME}.service" >/dev/null
if ! systemctl restart "${SERVICE_NAME}.service"; then
  printf 'Сервис не запустился. Последние строки лога:\n' >&2
  journalctl -u "${SERVICE_NAME}.service" -n 30 --no-pager >&2 || true
  exit 1
fi

active=0
i=0
while [ "$i" -lt 20 ]; do
  if systemctl is-active --quiet "${SERVICE_NAME}.service"; then
    active=1
    break
  fi
  sleep 0.25
  i=$((i + 1))
done
if [ "$active" -ne 1 ]; then
  printf 'Сервис не активен. Статус и лог:\n' >&2
  systemctl --no-pager --full status "${SERVICE_NAME}.service" >&2 || true
  journalctl -u "${SERVICE_NAME}.service" -n 30 --no-pager >&2 || true
  exit 1
fi

# ---- Сохраняем параметры для следующих запусков/обновлений ----

{
  printf '# Параметры установки newyear-tree (используются deploy/install.sh)\n'
  printf 'APP_USER=%s\n' "$APP_USER"
  printf 'APP_GROUP=%s\n' "$APP_GROUP"
  printf 'LISTEN_ADDR=%s\n' "$LISTEN_ADDR"
  printf 'MOD_KEY=%s\n' "$MOD_KEY"
  printf 'EXTRA_FLAGS=%s\n' "$EXTRA_FLAGS"
} > "$STATE_FILE"
chown root:root "$STATE_FILE" 2>/dev/null || true
chmod 0600 "$STATE_FILE"
printf '+ параметры установки сохранены: %s\n' "$STATE_FILE"

# ---- Проверка, что ёлка отвечает ----

check_host="${LISTEN_ADDR%:*}"
check_port="${LISTEN_ADDR##*:}"
if [ -z "$check_host" ] || [ "$check_host" = "0.0.0.0" ] || [ "$check_host" = "[::]" ] || [ "$check_host" = "::" ]; then
  check_host="127.0.0.1"
fi
URL="http://${check_host}:${check_port}/"

HTTP_TOOL=""
if command -v curl >/dev/null 2>&1; then
  HTTP_TOOL="curl"
elif command -v wget >/dev/null 2>&1; then
  HTTP_TOOL="wget"
fi

check_url() {
  case "$HTTP_TOOL" in
    curl) curl -fsS --max-time 2 -o /dev/null "$1" 2>/dev/null ;;
    wget) wget -q -T 2 -O /dev/null "$1" 2>/dev/null ;;
    *) return 1 ;;
  esac
}

healthy=-1
if [ -n "$HTTP_TOOL" ]; then
  healthy=0
  i=0
  while [ "$i" -lt 20 ]; do
    if check_url "$URL"; then
      healthy=1
      break
    fi
    sleep 0.5
    i=$((i + 1))
  done
fi

printf '\nГотово! newyear-tree установлен и запущен:\n'
printf '  сервис:       %s.service\n' "$SERVICE_NAME"
printf '  пользователь: %s:%s\n' "$APP_USER" "$APP_GROUP"
printf '  бинарник:     %s\n' "$TARGET_BIN"
printf '  история чата: %s\n' "$HISTORY_FILE"
printf '  адрес:        %s\n' "$URL"
if [ -n "$MOD_KEY" ]; then
  printf '  модерация:    включена\n'
  printf '  ключ:         %s\n' "$MOD_KEY"
  printf '  ссылка мод.:  %s?mod=%s\n' "$URL" "$MOD_KEY"
else
  printf '  модерация:    выключена (-m auto включит и сгенерирует ключ)\n'
fi
printf '  флаги:        %s\n' "$DEFAULT_APP_FLAGS"
if [ -n "$EXTRA_FLAGS" ]; then
  printf '  доп. флаги:   %s\n' "$EXTRA_FLAGS"
fi
printf '  параметры:    %s\n' "$STATE_FILE"
printf '\n'
if [ "$healthy" -eq 1 ]; then
  printf 'Проверка: %s отвечает.\n' "$URL"
elif [ "$healthy" -eq 0 ]; then
  printf 'Внимание: сервис запущен, но %s не ответил — проверьте адрес/фаервол.\n' "$URL" >&2
else
  printf 'Проверка: curl/wget не найдены — откройте %s вручную.\n' "$URL"
fi
printf 'Логи:    journalctl -u %s -f\n' "$SERVICE_NAME"
printf 'Статус:  systemctl status %s\n' "$SERVICE_NAME"
printf 'Стоп:    systemctl stop %s\n' "$SERVICE_NAME"
