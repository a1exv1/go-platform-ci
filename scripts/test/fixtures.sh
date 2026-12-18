#!/usr/bin/env bash
# Прогон общих задач из taskfiles/ на фикстурах tests/ и отрицательные случаи.
# Запуск из любого каталога: scripts/test/fixtures.sh
# Нужен локальный Docker. Если сокет нестандартный (не /var/run/docker.sock),
# задайте DOCKER_HOST: его читают testcontainers и ko, а не контекст docker CLI.
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
fixture="$root/tests/go-library"
service="$root/tests/go-service"
fails=0
tmps=""
images=""

cleanup() {
  for d in $tmps; do rm -rf "$d"; done
  for f in "$fixture" "$service"; do
    rm -f "$f/report.xml" "$f/coverage.out" "$f/.golangci.yml"
  done
  for i in $images; do docker rmi -f "$i" >/dev/null 2>&1 || true; done
}
trap cleanup EXIT

pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

# check <описание> <ожидаемый исход: ok|fail> <команда...>
check() {
  desc=$1 want=$2
  shift 2
  if "$@" >/dev/null 2>&1; then got=ok; else got=fail; fi
  if [ "$got" = "$want" ]; then pass "$desc"; else fail "$desc (ожидалось $want, получено $got)"; fi
}

# make_copy [каталог фикстуры] — копия фикстуры (по умолчанию tests/go-library)
# во временном git-репозитории; include переписан на абсолютный путь.
# Путь копии кладётся в COPY (подоболочка потеряла бы tmps).
make_copy() {
  src=${1:-$fixture}
  COPY=$(mktemp -d)
  tmps="$tmps $COPY"
  cp -R "$src/." "$COPY/"
  rm -f "$COPY/report.xml" "$COPY/coverage.out" "$COPY/.golangci.yml"
  rm -rf "$COPY/.bin"
  sed "s#\.\./\.\./taskfiles/#$root/taskfiles/#" "$src/Taskfile.yml" >"$COPY/Taskfile.yml"
  (cd "$COPY" && git init -q && git add -A &&
    git -c user.name=t -c user.email=t@example.com commit -q -m init)
}

# --- test: report.xml и coverage.out, строка total ---
rm -f "$fixture/report.xml" "$fixture/coverage.out"
out=$(task -d "$fixture" test 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 0 ] && [ -f "$fixture/report.xml" ] && [ -f "$fixture/coverage.out" ] &&
  printf '%s\n' "$out" | grep -Eq 'total:[[:space:]]+\(statements\)[[:space:]]+[0-9.]+%'; then
  pass "test: код 0, report.xml, coverage.out, total"
else
  fail "test (код $rc)"
  printf '%s\n' "$out" | tail -n 20
fi

# --- положительные случаи на чистой копии ---
make_copy
good=$COPY
check "tidy-check на чистой копии" ok task -d "$good" tidy-check
check "generate-check на чистой копии" ok task -d "$good" generate-check

hi=$(task -d "$good" has-integration 2>/dev/null) || hi="<ошибка>"
if [ "$hi" = "true" ]; then pass "has-integration печатает true на фикстуре"; else fail "has-integration: '$hi'"; fi

# --- копия без *_integration_test.go: has-integration печатает false ---
make_copy
find "$COPY" -name '*_integration_test.go' -delete
hi=$(task -d "$COPY" has-integration 2>/dev/null) || hi="<ошибка>"
if [ "$hi" = "false" ]; then pass "has-integration печатает false без интеграционных тестов"; else fail "has-integration: '$hi'"; fi

# --- test не запускает интеграционный тест (его имени нет в report.xml) ---
if ! grep -q 'TestHello' "$fixture/report.xml"; then
  fail "report.xml не содержит обычных тестов, проверка бессмысленна"
elif grep -q 'TestIntegrationBusyboxRuns' "$fixture/report.xml"; then
  fail "test запустил интеграционный тест"
else
  pass "test не запускает интеграционный тест"
fi

# --- test-integration: нужен локальный Docker (при нестандартном сокете задайте DOCKER_HOST) ---
# Тест существует только под тегом integration, поэтому код 0 означает, что он выполнен.
listed=$(cd "$fixture" && GOTOOLCHAIN=local go test -tags integration -list 'Integration' ./... 2>&1) || listed=""
out=$(task -d "$fixture" test-integration 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 0 ] && printf '%s\n' "$listed" | grep -q 'TestIntegrationBusyboxRuns'; then
  pass "test-integration: код 0, интеграционный тест выполнен"
else
  fail "test-integration (код $rc)"
  printf '%s\n' "$out" | tail -n 20
fi

# --- отрицательный случай: лишний require ---
make_copy
printf '\nrequire example.com/unused v1.0.0\n' >>"$COPY/go.mod"
check "tidy-check падает на лишнем require" fail task -d "$COPY" tidy-check

# --- отрицательный случай: испорченный сгенерированный файл ---
make_copy
echo '// порча' >>"$COPY/greet/greet_gen.go"
git -C "$COPY" -c user.name=t -c user.email=t@example.com commit -q -a -m corrupt
check "generate-check падает на испорченном файле" fail task -d "$COPY" generate-check

# --- отрицательный случай: генератор создаёт новый неотслеживаемый файл ---
make_copy
git -C "$COPY" rm -q -f greet/greet_gen.go
git -C "$COPY" -c user.name=t -c user.email=t@example.com commit -q -m rm
check "generate-check падает на новом неотслеживаемом файле" fail task -d "$COPY" generate-check

# --- lint: эталон + .golangci.local.yml, golangci-lint из .bin/ ---
header='# Сгенерировано task lint-config из golangci/base.yml go-platform-ci и .golangci.local.yml. Не редактировать.'
out=$(task -d "$fixture" lint 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 0 ]; then pass "lint на фикстуре: код 0"; else
  fail "lint на фикстуре (код $rc)"
  printf '%s\n' "$out" | tail -n 20
fi
cfg="$fixture/.golangci.yml"
if [ -f "$cfg" ] && [ "$(head -n 1 "$cfg")" = "$header" ] &&
  grep -Eq '^[[:space:]]+platform:' "$cfg" && grep -Eq '^[[:space:]]+local-greet-no-http:' "$cfg"; then
  pass ".golangci.yml: заголовок, правило platform и правило из .golangci.local.yml"
else
  fail ".golangci.yml не содержит заголовка или правил platform/local-greet-no-http"
fi

# --- отрицательный случай: net/http в greet запрещён локальным правилом ---
make_copy
cat >"$COPY/greet/status.go" <<'GO'
package greet

import "net/http"

// StatusOK — код успешного ответа.
const StatusOK = http.StatusOK
GO
out=$(task -d "$COPY" lint 2>&1) && rc=0 || rc=$?
if [ "$rc" -ne 0 ] && printf '%s\n' "$out" | grep -q depguard; then
  pass "lint падает на net/http в greet (depguard)"
else
  fail "lint на net/http в greet: код $rc, depguard в выводе не найден"
  printf '%s\n' "$out" | tail -n 20
fi

# --- без .golangci.local.yml: конфиг равен эталону с заголовком ---
make_copy
rm -f "$COPY/.golangci.local.yml"
check "lint без .golangci.local.yml" ok task -d "$COPY" lint
if { echo "$header"; cat "$root/golangci/base.yml"; } | cmp -s - "$COPY/.golangci.yml"; then
  pass ".golangci.yml без локальной части равен эталону с заголовком"
else
  fail ".golangci.yml без локальной части отличается от эталона с заголовком"
fi

# ===================== фикстура сервиса tests/go-service =====================

check "service: arch-lint" ok task -d "$service" arch-lint
check "service: proto-lint" ok task -d "$service" proto-lint
check "service: test" ok task -d "$service" test
out=$(task -d "$service" lint 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 0 ]; then pass "service: lint"; else
  fail "service: lint (код $rc)"
  printf '%s\n' "$out" | tail -n 20
fi

# --- отрицательный случай: domain импортирует app ---
make_copy "$service"
cat >"$COPY/internal/domain/bad.go" <<'GO'
package domain

import "github.com/a1exv1/go-platform-ci/tests/go-service/internal/app"

// Bad нарушает правило: domain не зависит от app.
var Bad = app.Describe
GO
out=$(task -d "$COPY" arch-lint 2>&1) && rc=0 || rc=$?
if [ "$rc" -ne 0 ] && printf '%s\n' "$out" | grep -q 'internal/domain/bad.go:3'; then
  pass "service: arch-lint падает, если domain импортирует app"
else
  fail "service: arch-lint на domain -> app: код $rc, нарушения в выводе нет"
  printf '%s\n' "$out" | tail -n 20
fi

# --- отрицательный случай: proto без пакета нарушает buf lint ---
make_copy "$service"
sed -i.orig '/^package /d' "$COPY/api/proto/fixture/v1/fixture.proto"
rm -f "$COPY/api/proto/fixture/v1/fixture.proto.orig"
check "service: proto-lint падает на proto без package" fail task -d "$COPY" proto-lint

# --- proto-breaking: против ветки main временного репозитория ---
make_copy "$service"
git -C "$COPY" branch -M main
check "service: proto-breaking без изменений" ok task -d "$COPY" proto-breaking
sed -i.orig '/^  string message = 1;/d' "$COPY/api/proto/fixture/v1/fixture.proto"
rm -f "$COPY/api/proto/fixture/v1/fixture.proto.orig"
check "service: proto-breaking падает на удалённом поле" fail task -d "$COPY" proto-breaking

# --- image: ko собирает образ в локальный Docker, ldflags подставлены ---
# build_image <описание> [переменные task...] — собирает образ в новой копии фикстуры
# сервиса и проверяет, что он печатает version=v9.9.9 commit=abc; ссылка — в img.
build_image() {
  desc=$1
  shift
  make_copy "$service"
  img=""
  rc=0
  task -d "$COPY" image PUSH=false VERSION=v9.9.9 COMMIT=abc \
    BUILDINFO_PACKAGE=github.com/a1exv1/go-platform-ci/tests/go-service/internal/buildinfo \
    "$@" >"$COPY/.image.out" 2>"$COPY/.image.log" || rc=$?
  if [ "$rc" -ne 0 ]; then
    fail "image ($desc): код $rc"
    tail -n 20 "$COPY/.image.log"
    return 0
  fi
  img=$(tail -n 1 "$COPY/.image.out")
  # ko добавляет и тег latest — его тоже убирает cleanup.
  if [ -n "$img" ]; then images="$images $img ${img%:*}:latest"; fi
  run=$( [ -n "$img" ] && docker run --rm "$img" 2>/dev/null) || run="<ошибка docker run>"
  if [ "$run" = "version=v9.9.9 commit=abc" ]; then
    pass "image ($desc): $img печатает version=v9.9.9 commit=abc"
  else
    fail "image ($desc): образ '$img' напечатал '$run'"
    tail -n 20 "$COPY/.image.log"
  fi
}

build_image "MAIN_PACKAGE со слешем в конце" MAIN_PACKAGE=./cmd/fixture-service/
build_image "MAIN_PACKAGE по умолчанию"
user=$( [ -n "$img" ] && docker inspect -f '{{.Config.User}}' "$img" 2>/dev/null) || user=""
case "$user" in
65532 | 65532:* | nonroot | nonroot:*) pass "image: пользователь $user" ;;
*) fail "image: пользователь '$user', ожидался 65532/nonroot" ;;
esac

# --- image: без MAIN_PACKAGE и с двумя каталогами в cmd/ — ошибка с подсказкой ---
make_copy "$service"
mkdir -p "$COPY/cmd/other"
cp "$COPY/cmd/fixture-service/main.go" "$COPY/cmd/other/main.go"
out=$(task -d "$COPY" image PUSH=false 2>&1) && rc=0 || rc=$?
if [ "$rc" -ne 0 ] && printf '%s\n' "$out" | grep -q 'MAIN_PACKAGE'; then
  pass "image: два каталога в cmd/ без MAIN_PACKAGE — ошибка с подсказкой"
else
  fail "image с двумя каталогами в cmd/: код $rc, подсказки про MAIN_PACKAGE нет"
  printf '%s\n' "$out" | tail -n 20
fi

if [ "$fails" -ne 0 ]; then
  echo "ИТОГ: провалено проверок: $fails"
  exit 1
fi
echo "ИТОГ: все проверки пройдены"
