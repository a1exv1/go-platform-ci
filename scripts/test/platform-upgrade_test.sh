#!/usr/bin/env bash
# Тесты scripts/platform-upgrade.sh: сравнение версии шаблона из .platform.yaml с последним релизом.
# Запуск из любого каталога: scripts/test/platform-upgrade_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
script="$root/scripts/platform-upgrade.sh"
fails=0

pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

n=0
# yaml <содержимое> — пишет .platform.yaml, путь в PY.
yaml() {
  n=$((n + 1))
  PY="$tmp/platform-$n.yaml"
  printf '%s\n' "$1" >"$PY"
}

# expect <описание> <код> <файл> <latest> [фрагмент вывода]
expect() {
  desc=$1 want=$2 file=$3 latest=$4 frag=${5:-}
  out=$("$script" "$file" "$latest" 2>&1) && rc=0 || rc=$?
  if [ "$rc" -eq "$want" ] && { [ -z "$frag" ] || printf '%s' "$out" | grep -qF -- "$frag"; }; then
    pass "$desc"
  else
    fail "$desc (код $rc, ожидался $want; вывод: $out)"
  fi
}

yaml 'template: v0.1.0'
expect "новее: v0.1.0 -> v0.2.0" 0 "$PY" v0.2.0 "current=v0.1.0 latest=v0.2.0 upgrade=true"
expect "равные версии" 0 "$PY" v0.1.0 "current=v0.1.0 latest=v0.1.0 upgrade=false"
expect "текущая новее" 0 "$PY" v0.0.9 "current=v0.1.0 latest=v0.0.9 upgrade=false"

yaml 'template: v0.9.0'
expect "числовое сравнение: v0.10.0 новее v0.9.0" 0 "$PY" v0.10.0 "upgrade=true"

yaml 'template: "v1.2.3" # закреплённая версия'
expect "кавычки и комментарий" 0 "$PY" v1.2.4 "current=v1.2.3 latest=v1.2.4 upgrade=true"

yaml "module: example.com/x
template: 'v0.1.0'
features: []"
expect "поле среди других, одинарные кавычки" 0 "$PY" v0.1.1 "current=v0.1.0 latest=v0.1.1 upgrade=true"

expect "нет файла" 2 "$tmp/missing.yaml" v0.2.0 "не найден"

yaml 'module: example.com/x'
expect "нет поля template" 2 "$PY" v0.2.0 "нет верхнеуровневого поля template"

yaml 'template:foo'
expect "template:foo без пробела не поле" 2 "$PY" v0.2.0 "нет верхнеуровневого поля template"

yaml '  template: v0.1.0'
expect "вложенное поле не считается" 2 "$PY" v0.2.0 "нет верхнеуровневого поля template"

yaml 'template: main'
expect "неверная версия в файле" 2 "$PY" v0.2.0 "не вида vX.Y.Z"

yaml 'template: v0.1.0'
expect "неверная последняя версия" 2 "$PY" v0.2 "не вида vX.Y.Z"
expect "предрелиз не принимается" 2 "$PY" v0.2.0-rc1 "не вида vX.Y.Z"

yaml 'template: v0.1.0'
out=$("$script" "$PY" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 0 ] && [ "$out" = "current=v0.1.0" ]; then pass "режим проверки одного файла"; else fail "режим проверки одного файла ($rc: $out)"; fi
yaml 'module: x'
out=$("$script" "$PY" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "режим проверки: нет поля -> 2"; else fail "режим проверки: нет поля ($rc)"; fi

if "$script" "$PY" a b >/dev/null 2>&1; then rc=0; else rc=$?; fi
if [ "$rc" -eq 2 ]; then pass "неверное число аргументов"; else fail "неверное число аргументов (код $rc)"; fi

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
