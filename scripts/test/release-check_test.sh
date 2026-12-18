#!/usr/bin/env bash
# Тесты scripts/release-check.sh и scripts/release-notes.sh: таблица случаев проверки
# CHANGELOG и тегов перед выпуском, текст раздела для GitHub Release.
# Образцы CHANGELOG — в scripts/test/testdata/, неверные варианты получаются из них через sed.
# Запуск из любого каталога: scripts/test/release-check_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
check="$root/scripts/release-check.sh"
notes="$root/scripts/release-notes.sh"
data="$root/scripts/test/testdata"
fails=0

pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

today=2026-12-18
valid="$data/changelog-release.md"
first="$data/changelog-first.md"

n=0
# changelog <sed-выражение> [образец] — пишет изменённую копию образца, путь в CL.
changelog() {
  n=$((n + 1))
  CL="$tmp/changelog-$n.md"
  sed -e "$1" "${2:-$valid}" >"$CL"
}

# tags <строки…> — пишет файл существующих тегов, путь в TAGS.
tags() {
  n=$((n + 1))
  TAGS="$tmp/tags-$n.txt"
  : >"$TAGS"
  for t in "$@"; do printf '%s\n' "$t" >>"$TAGS"; done
}

# expect <описание> <код> <версия> <changelog> [фрагменты вывода…]
expect() {
  desc=$1 want=$2 version=$3 cl=$4
  shift 4
  out=$("$check" "$version" "$cl" "$today" "$TAGS" 2>&1) && rc=0 || rc=$?
  missing=""
  for frag in "$@"; do
    printf '%s' "$out" | grep -qF -- "$frag" || missing="$missing '$frag'"
  done
  if [ "$rc" -eq "$want" ] && [ -z "$missing" ]; then
    pass "$desc"
  else
    fail "$desc: код $rc (ожидался $want), нет в выводе:$missing; вывод: $out"
  fi
}

# Корректные случаи.
tags v0.1.0
expect "корректный CHANGELOG" 0 v0.2.0 "$valid" "можно выпускать"
tags
expect "первый выпуск, тегов нет" 0 v0.1.0 "$first"
tags "" latest v0.1.0-rc.1 "  v0.1.0  " "v0.1.0$(printf '\r')" "v9.0.0 # не тег" v1 release-v9.9.9
expect "строки не вида vX.Y.Z в списке тегов пропускаются" 0 v0.2.0 "$valid"

# Раздел версии.
tags v0.1.0
changelog '/^## \[0\.2\.0\]/d'
expect "нет раздела" 1 v0.2.0 "$CL" "## [0.2.0] - $today"
changelog 's/^## \[0\.2\.0\] - 2026-12-18$/## [0.2.0] - 2026-12-17/'
expect "дата не сегодняшняя" 1 v0.2.0 "$CL" "2026-12-17" "$today"
changelog 's/^## \[0\.2\.0\] - 2026-12-18$/## [0.2.0]/'
expect "раздел без даты" 1 v0.2.0 "$CL" "$today"
changelog '/^## \[0\.2\.0\]/,/^## \[0\.1\.0\]/{/^## /!d;}'
expect "пустой раздел" 1 v0.2.0 "$CL" "пуст"

# Ссылки внизу.
changelog '/^\[0\.2\.0\]:/d'
expect "нет ссылки на версию" 1 v0.2.0 "$CL" "[0.2.0]:"
changelog 's#^\[0\.2\.0\]: .*#[0.2.0]: https://github.com/a1exv1/go-platform-ci/releases/tag/v0.2.0#'
expect "ссылка на версию releases/tag" 0 v0.2.0 "$CL"
changelog 's#^\[0\.2\.0\]: .*#[0.2.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...v0.1.1#'
expect "ссылка на версию ведёт на другую версию" 1 v0.2.0 "$CL" "[0.2.0]:"
changelog 's#^\[Unreleased\]: .*#[Unreleased]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...HEAD#'
expect "[Unreleased] не обновлён" 1 v0.2.0 "$CL" "[Unreleased]:" "v0.2.0...HEAD"
changelog '/^\[Unreleased\]:/d'
expect "нет ссылки [Unreleased]" 1 v0.2.0 "$CL" "[Unreleased]:"

# Версия и теги.
tags v0.1.0 v0.2.0
expect "тег уже есть" 1 v0.2.0 "$valid" "v0.2.0 уже есть"
tags v0.1.0 v0.3.0
expect "версия меньше существующей" 1 v0.2.0 "$valid" "v0.3.0"
tags v0.2.0
expect "v0.1.0 при существующем v0.2.0" 1 v0.1.0 "$first" "v0.2.0"
# Сравнение числовое, не строковое: 0.10.0 > 0.9.0.
changelog 's/0\.1\.0/0.10.0/g' "$first"
tags v0.9.0 v0.2.0
expect "v0.10.0 после v0.9.0" 0 v0.10.0 "$CL"
changelog 's/0\.1\.0/0.9.0/g' "$first"
tags v0.10.0
expect "v0.9.0 при существующем v0.10.0" 1 v0.9.0 "$CL" "v0.10.0"
changelog 's/0\.1\.0/1.0.0/g' "$first"
tags v0.99.99
expect "мажорная версия больше" 0 v1.0.0 "$CL"

# Формат версии.
tags v0.1.0
expect "0.2.0 без v" 1 0.2.0 "$valid" "vX.Y.Z"
expect "предрелиз v0.2.0-rc.1" 1 v0.2.0-rc.1 "$valid" "vX.Y.Z"
expect "ведущий ноль v0.02.0" 1 v0.02.0 "$valid" "vX.Y.Z"
expect "пустая версия" 1 "" "$valid" "vX.Y.Z"

# Несколько ошибок сразу — все в выводе.
changelog 's/^## \[0\.2\.0\] - 2026-12-18$/## [0.2.0] - 2026-12-01/; /^\[0\.2\.0\]:/d; s#compare/v0\.2\.0\.\.\.HEAD#compare/v0.1.0...HEAD#'
tags v0.1.0 v0.2.0
expect "несколько ошибок сразу" 1 v0.2.0 "$CL" "2026-12-01" "[0.2.0]:" "[Unreleased]:" "v0.2.0 уже есть"

# Неверный вызов.
tags v0.1.0
out=$("$check" v0.2.0 "$valid" "$today" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "неверное число аргументов -> код 2"; else fail "неверное число аргументов: код $rc"; fi
expect "нет файла CHANGELOG" 2 v0.2.0 "$tmp/missing.md" "не найден"
out=$("$check" v0.2.0 "$valid" "$today" "$tmp/missing.txt" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "нет файла тегов -> код 2"; else fail "нет файла тегов: код $rc, вывод: $out"; fi
out=$("$check" v0.2.0 "$valid" 18.12.2026 "$TAGS" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "дата не YYYY-MM-DD -> код 2"; else fail "дата не YYYY-MM-DD: код $rc, вывод: $out"; fi

# release-notes.sh: тело раздела без заголовка и без пустых строк по краям.
# notes_ok <описание> <версия> <changelog> <ожидаемый файл>
notes_ok() {
  got=$("$notes" "$2" "$3" 2>&1) && rc=0 || rc=$?
  if [ "$rc" -eq 0 ] && [ "$got" = "$(cat "$4")" ]; then
    pass "release-notes: $1"
  else
    fail "release-notes: $1: код $rc, вывод:
$got"
  fi
}
notes_ok "раздел между заголовками" v0.2.0 "$valid" "$data/notes-0.2.0.md"
notes_ok "последний раздел перед ссылками" v0.1.0 "$valid" "$data/notes-0.1.0.md"
notes_ok "раздел первого выпуска" v0.1.0 "$first" "$data/notes-0.1.0.md"
# CRLF: проверка проходит, в тексте Release нет \r.
n=$((n + 1))
crlf="$tmp/changelog-$n.md"
sed 's/$/\r/' "$valid" >"$crlf"
tags v0.1.0
expect "CHANGELOG с CRLF" 0 v0.2.0 "$crlf" "можно выпускать"
notes_ok "CHANGELOG с CRLF" v0.2.0 "$crlf" "$data/notes-0.2.0.md"
# [0.1.0] не путается с [0.10.0].
n=$((n + 1))
both="$tmp/changelog-$n.md"
{
  sed -n '1,/^## \[Unreleased\]/p' "$valid"
  printf '\n## [0.10.0] - 2026-12-18\n\n- Десятая версия.\n\n'
  sed -n '/^## \[0\.1\.0\]/,$p' "$valid"
} >"$both"
notes_ok "[0.1.0] при наличии [0.10.0]" v0.1.0 "$both" "$data/notes-0.1.0.md"
# Последний раздел в конце файла, ссылок внизу нет.
changelog '/^\[[^]]*\]: /d'
notes_ok "последний раздел в конце файла без ссылок" v0.1.0 "$CL" "$data/notes-0.1.0.md"
out=$("$notes" v0.3.0 "$valid" 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 1 ]; then pass "release-notes: нет раздела -> код 1"; else fail "release-notes: нет раздела: код $rc, вывод: $out"; fi
out=$("$notes" v0.2.0 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "release-notes: неверное число аргументов -> код 2"; else fail "release-notes: неверное число аргументов: код $rc"; fi

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
