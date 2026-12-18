#!/usr/bin/env bash
# Сравнивает версию шаблона в .platform.yaml сервиса с последним релизом шаблона.
#
# Использование:
#   platform-upgrade.sh <platform_yaml> <latest_template_tag>
#   platform-upgrade.sh <platform_yaml>            # только проверка файла: печатает current=<v>
# platform_yaml — файл с верхнеуровневой строкой «template: vX.Y.Z» (кавычки и комментарий
# в конце строки допустимы; yq не нужен); latest_template_tag — vX.Y.Z (предрелизы и ведущие
# нули не принимаются).
#
# Печатает «current=<v> latest=<v> upgrade=<true|false>»; upgrade=true, только если latest
# строго больше current (числовое сравнение).
#
# Коды: 0 — успех; 2 — неверные аргументы, нет файла или поля template, версия не вида vX.Y.Z.
set -eu

if [ "$#" -ne 1 ] && [ "$#" -ne 2 ]; then
  echo "использование: $0 <platform_yaml> [<latest_template_tag>]" >&2
  exit 2
fi
file=$1
latest=${2:-}

if [ ! -f "$file" ]; then
  echo "platform-upgrade: $file не найден" >&2
  exit 2
fi

semver='v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'

line=$(tr -d '\r' <"$file" | grep -E '^template:([[:space:]]|$)' | head -n 1 || true)
if [ -z "$line" ]; then
  echo "platform-upgrade: в $file нет верхнеуровневого поля template" >&2
  exit 2
fi
# Значение: после «template:», без комментария, пробелов и кавычек.
current=$(printf '%s' "$line" | sed -E 's/^template:[[:space:]]*//; s/[[:space:]]+#.*$//; s/[[:space:]]+$//; s/^"(.*)"$/\1/; s/^'"'"'(.*)'"'"'$/\1/')

if [ "$#" -eq 1 ]; then
  if ! printf '%s' "$current" | grep -Eq "^$semver\$"; then
    echo "platform-upgrade: версия '$current' не вида vX.Y.Z (например v0.2.0)" >&2
    exit 2
  fi
  echo "current=$current"
  exit 0
fi

for v in "$current" "$latest"; do
  if ! printf '%s' "$v" | grep -Eq "^$semver\$"; then
    echo "platform-upgrade: версия '$v' не вида vX.Y.Z (например v0.2.0)" >&2
    exit 2
  fi
done

newer=$(printf '%s\n%s\n' "${current#v}" "${latest#v}" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
if [ "$current" != "$latest" ] && [ "$newer" = "${latest#v}" ]; then
  upgrade=true
else
  upgrade=false
fi
echo "current=$current latest=$latest upgrade=$upgrade"
