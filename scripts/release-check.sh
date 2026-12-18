#!/usr/bin/env bash
# Проверяет перед выпуском, что версию можно выпускать: формат версии, раздел и ссылки
# в CHANGELOG (Keep a Changelog), отсутствие тега и рост версии.
# Тег, однажды попавший в proxy.golang.org, заменить нельзя, поэтому проверка идёт до его создания.
#
# Использование:
#   release-check.sh <version> <changelog_path> <today> <existing_tags_file>
# version — vX.Y.Z (предрелизы и ведущие нули не принимаются); today — дата выпуска YYYY-MM-DD
# (в workflow — date -u +%F, UTC); existing_tags_file — по тегу на строку, строки не вида
# vX.Y.Z пропускаются.
#
# Правила:
#   - в CHANGELOG есть раздел «## [X.Y.Z] - <today>» и он не пуст;
#   - внизу есть ссылка «[X.Y.Z]: …/releases/tag/vX.Y.Z» или «[X.Y.Z]: …/compare/vA.B.C...vX.Y.Z»;
#   - ссылка «[Unreleased]: …/compare/vX.Y.Z...HEAD»;
#   - тега vX.Y.Z нет, и версия больше наибольшего существующего тега vX.Y.Z (числовое сравнение).
#
# Коды: 0 — можно выпускать; 1 — найдены проблемы (печатаются все сразу);
#       2 — неверные аргументы, нет файла или дата не YYYY-MM-DD.
set -eu

if [ "$#" -ne 4 ]; then
  echo "использование: $0 <version> <changelog_path> <today YYYY-MM-DD> <existing_tags_file>" >&2
  exit 2
fi
version=$1
changelog=$2
today=$3
tags_file=$4

for f in "$changelog" "$tags_file"; do
  if [ ! -f "$f" ]; then
    echo "release-check: $f не найден" >&2
    exit 2
  fi
done
if ! printf '%s' "$today" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'; then
  echo "release-check: дата выпуска должна быть YYYY-MM-DD, получено '$today'" >&2
  exit 2
fi

semver='v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'
problems=""
problem() { problems="$problems
- $1"; }

if ! printf '%s' "$version" | grep -Eq "^$semver\$"; then
  echo "release-check: версия '$version' не вида vX.Y.Z (например v0.2.0; без предрелизов и ведущих нулей)" >&2
  exit 1
fi
x=${version#v}
# Точки — единственные спецсимволы регулярного выражения в X.Y.Z.
xre=$(printf '%s' "$x" | sed 's/\./\\./g')
vre="v$xre"

# Раздел версии с датой выпуска.
header=$(grep -E "^## \[$xre\]([[:space:]]|\$)" "$changelog" | head -n 1 || true)
if [ -z "$header" ]; then
  problem "в $changelog нет раздела «## [$x] - $today»"
elif ! printf '%s' "$header" | grep -Eq "^## \[$xre\] - $today[[:space:]]*\$"; then
  problem "заголовок раздела «$header», ожидался «## [$x] - $today» (дата выпуска, UTC)"
elif [ -z "$("$(dirname "$0")/release-notes.sh" "$version" "$changelog")" ]; then
  problem "раздел «## [$x] - $today» пуст: опишите изменения версии"
fi

# Ссылки внизу.
if ! grep -Eq "^\[$xre\]: [^[:space:]]+/(releases/tag/$vre|compare/v[^[:space:]]+\.\.\.$vre)[[:space:]]*\$" "$changelog"; then
  problem "нет ссылки на версию: «[$x]: https://github.com/<owner>/<repo>/compare/<предыдущий тег>...$version» (для первой версии — «…/releases/tag/$version»)"
fi
if ! grep -Eq "^\[Unreleased\]: [^[:space:]]+/compare/$vre\.\.\.HEAD[[:space:]]*\$" "$changelog"; then
  problem "ссылка [Unreleased] не обновлена: ожидалась «[Unreleased]: https://github.com/<owner>/<repo>/compare/$version...HEAD»"
fi

# Теги: только строки вида vX.Y.Z, пробелы и \r по краям отбрасываются.
tags=$(tr -d '\r' <"$tags_file" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//' | grep -E "^$semver\$" || true)
if printf '%s\n' "$tags" | grep -qxF -- "$version"; then
  problem "тег $version уже есть: версию нельзя выпустить повторно, выберите следующую"
elif [ -n "$tags" ]; then
  latest=$(printf '%s\n' "$tags" | sed 's/^v//' | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
  newer=$(printf '%s\n%s\n' "$latest" "$x" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
  if [ "$newer" != "$x" ]; then
    problem "версия $version не больше последнего тега v$latest"
  fi
fi

if [ -n "$problems" ]; then
  echo "release-check: $version нельзя выпускать:$problems" >&2
  exit 1
fi
echo "release-check: $version можно выпускать"
