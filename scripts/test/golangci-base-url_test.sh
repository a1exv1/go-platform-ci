#!/usr/bin/env bash
# Тесты scripts/golangci-base-url.sh и сверка его тела с копией в taskfiles/go.yml.
# Запуск из любого каталога: scripts/test/golangci-base-url_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
script="$root/scripts/golangci-base-url.sh"
fails=0

pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

# ok <вход> <ожидаемый stdout> — код 0 и точный вывод.
ok() {
  got=$("$script" "$1" 2>/dev/null) && rc=0 || rc=$?
  if [ "$rc" -eq 0 ] && [ "$got" = "$2" ]; then
    pass "$1"
  else
    fail "$1: код $rc, вывод '$got', ожидалось '$2'"
  fi
}

# bad <вход> <фрагмент stderr> — код 2 и сообщение в stderr.
bad() {
  err=$("$script" "$1" 2>&1 >/dev/null) && rc=0 || rc=$?
  if [ "$rc" -eq 2 ] && printf '%s' "$err" | grep -qF -- "$2"; then
    pass "$1 -> код 2"
  else
    fail "$1: код $rc, stderr '$err', ожидался код 2 и '$2'"
  fi
}

raw=https://raw.githubusercontent.com/O/R/v0.1.0/golangci/base.yml

ok 'https://github.com/O/R.git//taskfiles/go.yml?ref=v0.1.0' "$raw"
ok 'git@github.com:O/R.git//taskfiles/go.yml?ref=v0.1.0' "$raw"
ok 'git@github.com/O/R.git//taskfiles/go.yml?ref=v0.1.0' "$raw"
ok 'https://raw.githubusercontent.com/O/R/v0.1.0/taskfiles/go.yml' "$raw"
ok '/abs/path/taskfiles/go.yml' '/abs/path/golangci/base.yml'

# Относительный путь разрешается от текущего каталога и нормализуется.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
tmp=$(cd "$tmp" && pwd)
mkdir -p "$tmp/ci/taskfiles" "$tmp/svc/sub"
cd "$tmp/svc/sub"
ok '../../ci/taskfiles/go.yml' "$tmp/ci/golangci/base.yml"
cd "$tmp/ci"
ok 'taskfiles/go.yml' "$tmp/ci/golangci/base.yml"
cd "$root"

msg='укажите ?ref=vX.Y.Z в include Taskfile'
bad 'https://github.com/O/R.git//taskfiles/go.yml' "$msg"
bad 'git@github.com:O/R.git//taskfiles/go.yml' "$msg"
bad 'http://127.0.0.1:8765/taskfiles/go.yml' "$msg"
bad 'https://gitlab.com/O/R.git//taskfiles/go.yml?ref=v0.1.0' 'неподдерживаемый'

# Тело функции встроено в задачу lint-config (удалённый Taskfile не может вызвать
# файл из ci); блоки между маркерами обязаны совпадать с точностью до отступов.
extract() {
  sed -n '/# >>> golangci-base-url/,/# <<< golangci-base-url/p' "$1" | sed 's/^[[:space:]]*//'
}
a=$(extract "$script")
b=$(extract "$root/taskfiles/go.yml")
if [ -n "$a" ] && [ "$a" = "$b" ]; then
  pass "тело скрипта совпадает с taskfiles/go.yml"
else
  fail "тело скрипта и taskfiles/go.yml расходятся"
  diff <(printf '%s\n' "$a") <(printf '%s\n' "$b") || true
fi

if [ "$fails" -ne 0 ]; then
  echo "ИТОГ: провалено проверок: $fails"
  exit 1
fi
echo "ИТОГ: все проверки пройдены"
