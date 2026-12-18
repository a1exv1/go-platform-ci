#!/usr/bin/env bash
# Статические проверки .github/workflows/*.yml, которые не ловят actionlint и zizmor.
# Запуск из любого каталога: scripts/test/workflows_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
fails=0
pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

# yq той же версии, что в taskfiles/go.yml (нужен Go); YQ переопределяет команду.
yq_version=$(sed -n 's/^[[:space:]]*YQ_VERSION:[[:space:]]*"\([^"]*\)".*/\1/p' "$root/taskfiles/go.yml")
if [ -z "$yq_version" ]; then
  echo "FAIL: YQ_VERSION в taskfiles/go.yml не найден"
  exit 1
fi
yq=${YQ:-"go run github.com/mikefarah/yq/v4@$yq_version"}

for f in "$root"/.github/workflows/*.yml; do
  name=${f#"$root"/}
  # github.job в jobs.<id>.concurrency пуст (контекст доступен только в шагах):
  # группы всех задач совпали бы, и задачи отменяли бы друг друга.
  bad=$(awk '
    /^[ \t]*concurrency:/ {
      c = 1; ind = match($0, /[^ \t]/)
      if (/github\.job/) print "строка " FNR ": " $0
      next
    }
    c && /[^ \t]/ && match($0, /[^ \t]/) <= ind { c = 0 }
    c && /github\.job/ { print "строка " FNR ": " $0 }
  ' "$f")
  if [ -z "$bad" ]; then
    pass "$name: в concurrency нет github.job"
  else
    fail "$name: github.job в concurrency (используйте имя задачи строкой): $bad"
  fi
  # В reusable workflow (on: workflow_call) соседний workflow вызывается только через $/:
  # ./ при вызове из другого репозитория указывает не на go-platform-ci той же версии.
  if grep -q '^[[:space:]]*workflow_call:' "$f"; then
    bad=$(grep -n -E '^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*["'\'']?\./' "$f" || true)
    if [ -z "$bad" ]; then
      pass "$name: reusable workflow не ссылается на ./"
    else
      fail "$name: в reusable workflow uses: ./ (используйте \$/): $bad"
    fi
  fi
  # Ключи with: у вызовов соседних workflow ($/ или ./) должны быть входами вызываемого
  # (on.workflow_call.inputs): actionlint вызовы через $/ не проверяет.
  calls=$($yq '.jobs | to_entries | .[]
    | select((.value.uses // "") | test("^(\$|\.)/\.github/workflows/"))
    | .key as $j | .value.uses as $u
    | (.value.with // {} | keys | .[]) as $k
    | $j + " " + $u + " " + $k' "$f")
  [ -n "$calls" ] || continue
  bad=""
  while read -r job uses key; do
    target="$root/${uses#*/}"
    if [ ! -f "$target" ]; then
      bad="$bad задача $job: нет файла ${uses#*/};"
      continue
    fi
    inputs=" $($yq '.on.workflow_call.inputs // {} | keys | join(" ")' "$target" </dev/null) "
    case "$inputs" in
    *" $key "*) ;;
    *) bad="$bad задача $job: входа $key нет в ${uses#*/};" ;;
    esac
  done <<EOF
$calls
EOF
  if [ -z "$bad" ]; then
    pass "$name: входы with: вызовов соседних workflow объявлены"
  else
    fail "$name: неизвестные входы:$bad"
  fi
done

# Агрегирующая задача ci-ok (единственная обязательная проверка) должна ждать все остальные
# задачи ci.yml, иначе новую задачу легко забыть.
ci="$root/.github/workflows/ci.yml"
missing=$($yq '[.jobs | keys | .[] | select(. != "ci-ok")] - (.jobs.ci-ok.needs // []) | join(" ")' "$ci")
if [ -z "$missing" ]; then
  pass "ci.yml: ci-ok ждёт все остальные задачи"
else
  fail "ci.yml: задачи не в ci-ok.needs: $missing"
fi

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
