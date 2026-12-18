#!/usr/bin/env bash
# Прогон общих задач из taskfiles/ на фикстурах tests/ и отрицательные случаи.
# Запуск из любого каталога: scripts/test/fixtures.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
fixture="$root/tests/go-library"
fails=0
tmps=""

cleanup() {
  for d in $tmps; do rm -rf "$d"; done
  rm -f "$fixture/report.xml" "$fixture/coverage.out" "$fixture/.golangci.yml"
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

# Копия фикстуры во временном git-репозитории; include переписан на абсолютный путь.
# Путь копии кладётся в COPY (подоболочка потеряла бы tmps).
make_copy() {
  COPY=$(mktemp -d)
  tmps="$tmps $COPY"
  cp -R "$fixture/." "$COPY/"
  rm -f "$COPY/report.xml" "$COPY/coverage.out"
  sed "s#\.\./\.\./taskfiles/go\.yml#$root/taskfiles/go.yml#" "$fixture/Taskfile.yml" >"$COPY/Taskfile.yml"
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

if [ "$fails" -ne 0 ]; then
  echo "ИТОГ: провалено проверок: $fails"
  exit 1
fi
echo "ИТОГ: все проверки пройдены"
