#!/usr/bin/env bash
# Статические проверки .github/workflows/*.yml, которые не ловят actionlint и zizmor.
# Запуск из любого каталога: scripts/test/workflows_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
fails=0
pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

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
done

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
