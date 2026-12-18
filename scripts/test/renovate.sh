#!/usr/bin/env bash
# Проверка пресетов Renovate: валидатор конфигов и сухой прогон извлечения зависимостей
# на копии тестового проекта. Токены не нужны, сеть — только для загрузки пакета renovate.
# Запуск из любого каталога: scripts/test/renovate.sh
set -eu

RENOVATE_VERSION="45.40.1"

root=$(cd "$(dirname "$0")/../.." && pwd)
fails=0
pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

for tool in npx jq git; do
  command -v "$tool" >/dev/null || { echo "нужен $tool" >&2; exit 2; }
done

renovate() { npx --yes --package "renovate@$RENOVATE_VERSION" renovate "$@"; }

# 1. Валидатор: все пресеты и renovate.json самого репозитория.
cd "$root"
if npx --yes --package "renovate@$RENOVATE_VERSION" renovate-config-validator --strict renovate/*.json renovate.json; then
  pass "renovate-config-validator"
else
  fail "renovate-config-validator"
fi

# 2. Извлечение: временный git-репозиторий с фикстурой и тестовыми файлами потребителя.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
repo="$work/repo"
mkdir -p "$repo/.github/workflows" "$repo/docs/fixture"
cp -R "$root/tests/go-library/." "$repo/"
cp "$root/taskfiles/go.yml" "$root/taskfiles/service.yml" "$work/"
mkdir "$repo/taskfiles"
cp "$work/go.yml" "$work/service.yml" "$repo/taskfiles/"

# Потребитель: оба include и версия ci в Taskfile (перезаписывает Taskfile фикстуры, нужный только здесь).
cat > "$repo/Taskfile.yml" <<'YML'
version: "3"
includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
    flatten: true
  service:
    taskfile: "https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0"
    flatten: true
YML

# Потребитель: вызов reusable workflow.
cat > "$repo/.github/workflows/ci.yml" <<'YML'
name: ci
on: [push]
jobs:
  ci:
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.1.0
YML

# Настоящие go-library.yml и go-service.yml: версии Go в env, версия Task во входе task-version
# и закреплённые по SHA actions.
cp "$root/.github/workflows/go-library.yml" "$root/.github/workflows/go-service.yml" "$repo/.github/workflows/"

# Тег пресета: не в корне, чтобы Renovate не пытался разрешить его как конфиг тестового репозитория.
cat > "$repo/docs/fixture/renovate.json" <<'JSON'
{ "extends": ["github>a1exv1/go-platform-ci//renovate/library#v0.1.0"] }
JSON

# Конфигурация прогона — копия пресета default как глобальная (локально github> не разрешить).
cp "$root/renovate/default.json" "$work/config.json"
git -C "$repo" init -q
git -C "$repo" add -A
git -C "$repo" -c user.name=t -c user.email=t@example.com commit -q -m fixture

log="$work/renovate.log"
if (cd "$repo" && RENOVATE_CONFIG_FILE="$work/config.json" LOG_LEVEL=debug LOG_FORMAT=json \
    renovate --platform=local --dry-run=extract >"$log" 2>"$work/renovate.err"); then
  pass "renovate --dry-run=extract завершился"
else
  fail "renovate --dry-run=extract: код ненулевой"
  tail -n 20 "$work/renovate.err" >&2
fi

# В debug-логе сообщение "Extracted dependencies" содержит packageFiles.<менеджер>[].{packageFile,deps}.
deps=$(jq -c 'select(.msg == "Extracted dependencies") | .packageFiles' "$log" 2>/dev/null | tail -n 1)
if [ -z "$deps" ]; then
  fail "в логе Renovate нет сообщения 'Extracted dependencies' с packageFiles (формат лога изменился?)"
  echo "msg-ы лога: $(jq -r '.msg' "$log" 2>/dev/null | sort -u | head -n 20 | tr '\n' ';')" >&2
else
  # Плоский список: manager, файл, depName, currentValue, datasource, depType.
  flat=$(printf '%s' "$deps" | jq -r '
    to_entries[] | .key as $m | .value[]? | .packageFile as $f | .deps[]?
    | [$m, $f, .depName, .currentValue, (.datasource // ""), (.depType // "")] | @tsv')

  # has <manager> <файл> <depName> <currentValue> <datasource>
  has() {
    if printf '%s\n' "$flat" | awk -F'\t' -v m="$1" -v f="$2" -v n="$3" -v v="$4" -v d="$5" \
      '$1==m && $2==f && $3==n && $4==v && $5==d {ok=1} END {exit !ok}'; then
      pass "извлечено: $3 $4 ($2)"
    else
      fail "не извлечено: manager=$1 файл=$2 depName=$3 версия=$4 datasource=$5"
    fi
  }

  # Все datasource-ы из аннотаций taskfiles/*.yml.
  has regex taskfiles/go.yml golangci/golangci-lint v2.16.0 github-releases
  has regex taskfiles/go.yml github.com/mikefarah/yq/v4 v4.55.1 go
  has regex taskfiles/go.yml gotest.tools/gotestsum v1.13.0 go
  has regex taskfiles/go.yml golang.org/x/vuln v1.11.0 go
  has regex taskfiles/service.yml github.com/google/ko v0.19.2 go
  has regex taskfiles/service.yml github.com/bufbuild/buf v1.76.0 go
  has regex taskfiles/service.yml github.com/fe3dback/go-arch-lint v1.19.3 go
  has regex taskfiles/service.yml gcr.io/distroless/static-debian13 nonroot docker
  # ci: оба ?ref= в Taskfile, вызов workflow и тег пресета.
  has regex Taskfile.yml a1exv1/go-platform-ci v0.1.0 github-tags
  has regex docs/fixture/renovate.json a1exv1/go-platform-ci v0.1.0 github-tags
  has github-actions .github/workflows/ci.yml a1exv1/go-platform-ci v0.1.0 github-tags
  # go-library.yml: обе версии Go из env и actions, закреплённые SHA с тегом в комментарии.
  gl=.github/workflows/go-library.yml
  ver() { sed -n "s/^  $1: \"\([^\"]*\)\".*/\1/p" "$root/$gl"; }
  has regex $gl golang "$(ver GO_OLDSTABLE)" golang-version
  has regex $gl golang "$(ver GO_STABLE)" golang-version
  has github-actions $gl actions/checkout v7.0.1 github-tags
  has github-actions $gl actions/setup-go v7.1.0 github-tags
  has github-actions $gl github/codeql-action v4.39.7 github-tags
  # Версия Task по умолчанию во входе task-version (значение без v, как ждёт setup-task).
  tv() { sed -n '/^      task-version:/,/default:/s/^ *default: "\([^"]*\)".*/\1/p' "$root/$1"; }
  has regex $gl go-task/task "$(tv $gl)" github-releases
  gs=.github/workflows/go-service.yml
  has regex $gs go-task/task "$(tv $gs)" github-releases
  # Закреплённые actions извлекаются вместе с digest (SHA из uses:).
  nodigest=$(printf '%s' "$deps" | jq -r --arg f "$gl" '
    .["github-actions"][]? | select(.packageFile == $f) | .deps[]?
    | select(.depType == "action" and ((.currentDigest // "") | test("^[0-9a-f]{40}$") | not)) | .depName')
  pinned=$(printf '%s' "$deps" | jq -r --arg f "$gl" '
    [.["github-actions"][]? | select(.packageFile == $f) | .deps[]?
    | select(.depType == "action" and ((.currentDigest // "") | test("^[0-9a-f]{40}$")))] | length')
  if [ -z "$nodigest" ] && [ "$pinned" -ge 6 ]; then
    pass "actions в $gl закреплены SHA ($pinned)"
  else
    fail "actions в $gl: без SHA '$nodigest', с SHA $pinned"
  fi

  # Образ ko попадает в извлечение ровно один раз (строка не должна совпасть двумя шаблонами).
  base=$(printf '%s\n' "$flat" | awk -F'\t' '$3=="gcr.io/distroless/static-debian13"' | wc -l | tr -d ' ')
  if [ "$base" = 1 ]; then pass "KO_BASE_IMAGE извлечён один раз"; else fail "KO_BASE_IMAGE извлечён $base раз"; fi

  refs=$(printf '%s\n' "$flat" | awk -F'\t' '$1=="regex" && $2=="Taskfile.yml" && $3=="a1exv1/go-platform-ci"' | wc -l | tr -d ' ')
  if [ "$refs" = 2 ]; then pass "оба ?ref= в Taskfile извлечены"; else fail "?ref= в Taskfile: найдено $refs, ожидалось 2"; fi
fi

# 3. Группа go-platform-ci: правило пресета действует на все три источника.
rule=$(jq -c '[.packageRules[] | select(.groupName == "go-platform-ci")] | length' "$root/renovate/default.json")
if [ "$rule" = 1 ]; then pass "в default.json одно правило группы go-platform-ci"; else fail "правил группы go-platform-ci: $rule"; fi

# 4. Статические проверки правил пресета default.
# check <описание> <jq-выражение, дающее true>
check() {
  if [ "$(jq -r "$2" "$root/renovate/default.json")" = true ]; then pass "$1"; else fail "$1"; fi
}
golang='[.packageRules[] | select(.matchDatasources == ["golang-version"])]'
check "golang-version: патчи отделены от минора (separateMinorPatch)" \
  "$golang | any(.separateMinorPatch == true and (has(\"matchUpdateTypes\") | not))"
check "golang-version: минор выключен" \
  "$golang | any(.matchUpdateTypes == [\"minor\"] and .enabled == false)"
check "мажоры всех зависимостей — через Dependency Dashboard" \
  '.packageRules | any((has("matchDatasources") or has("matchPackageNames") | not) and .matchUpdateTypes == ["major"] and .dependencyDashboardApproval == true)'
check "postUpdateOptions содержит gomodTidy" '.postUpdateOptions | index("gomodTidy") != null'
check "go-task/task: версия из тега без префикса v (extractVersion)" \
  '.packageRules | any(.matchPackageNames == ["go-task/task"] and .extractVersion == "^v(?<version>\\d+\\.\\d+\\.\\d+)$")'

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
