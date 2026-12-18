#!/usr/bin/env bash
# Печатает текст раздела версии из CHANGELOG (Keep a Changelog) — тело GitHub Release.
#
# Использование:
#   release-notes.sh <version> <changelog_path>
# version — vX.Y.Z или X.Y.Z. Печатаются строки после заголовка «## [X.Y.Z]…» до следующего
# заголовка «## » или до первой строки-ссылки («[…]: …»), без пустых строк в начале и в конце
# и без \r в концах строк.
#
# Коды: 0 — раздел найден (тело может быть пустым); 1 — раздела нет;
#       2 — неверные аргументы или нет файла.
set -eu

if [ "$#" -ne 2 ]; then
  echo "использование: $0 <version> <changelog_path>" >&2
  exit 2
fi
version=${1#v}
changelog=$2
if [ ! -f "$changelog" ]; then
  echo "release-notes: $changelog не найден" >&2
  exit 2
fi

awk -v h="## [$version]" '
  { sub(/\r$/, "") }
  found {
    if (/^## / || /^\[[^]]+\]: /) exit
    lines[++n] = $0
    next
  }
  index($0, h) == 1 && (length($0) == length(h) || substr($0, length(h) + 1, 1) == " ") { found = 1 }
  END {
    if (!found) {
      print "release-notes: в CHANGELOG нет раздела " h > "/dev/stderr"
      exit 1
    }
    s = 1
    while (s <= n && lines[s] ~ /^[ \t\r]*$/) s++
    e = n
    while (e >= s && lines[e] ~ /^[ \t\r]*$/) e--
    for (i = s; i <= e; i++) print lines[i]
  }
' "$changelog"
