#!/usr/bin/env bash
# Тесты scripts/version-check.sh: таблица случаев сверки версии workflow с ?ref= в Taskfile.
# git ls-remote подменяется заглушкой через GIT_LS_REMOTE, сеть не нужна.
# Запуск из любого каталога: scripts/test/version-check_test.sh
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
script="$root/scripts/version-check.sh"
fails=0

pass() { echo "PASS: $1"; }
fail() { echo "FAIL: $1"; fails=$((fails + 1)); }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

repo=a1exv1/go-platform-ci
wf="$repo/.github/workflows/go-library.yml"
tag_sha=1111111111111111111111111111111111111111
tag_peeled=2222222222222222222222222222222222222222
main_sha=3333333333333333333333333333333333333333

# Заглушка git ls-remote: аннотированный тег v0.1.0 (объект тега и коммит ^{}),
# ветка main. Печатает только запрошенные ссылки, как настоящий ls-remote.
# Аргументы пишутся в лог, чтобы проверить адрес запроса.
cat >"$tmp/ls-remote" <<SH
#!/bin/sh
echo "\$*" >>"$tmp/ls-remote.log"
shift
for want in "\$@"; do
  case "\$want" in
  'refs/tags/v0.1.0') printf '%s\trefs/tags/v0.1.0\n' $tag_sha ;;
  'refs/tags/v0.1.0^{}') printf '%s\trefs/tags/v0.1.0^{}\n' $tag_peeled ;;
  'refs/heads/main') printf '%s\trefs/heads/main\n' $main_sha ;;
  esac
done
SH
chmod +x "$tmp/ls-remote"
export GIT_LS_REMOTE="$tmp/ls-remote"

n=0
# taskfile <содержимое> — пишет Taskfile.yml в новый каталог, путь в TF.
taskfile() {
  n=$((n + 1))
  mkdir -p "$tmp/$n"
  TF="$tmp/$n/Taskfile.yml"
  printf '%s\n' "$1" >"$TF"
}

# expect <описание> <код> <фрагмент вывода> <workflow_ref> <workflow_sha> <workflow_repo> <caller_repo>
expect() {
  desc=$1 want=$2 frag=$3
  shift 3
  out=$("$script" "$@" "$TF" 2>&1) && rc=0 || rc=$?
  if [ "$rc" -eq "$want" ] && printf '%s' "$out" | grep -qF -- "$frag"; then
    pass "$desc"
  else
    fail "$desc: код $rc (ожидался $want), вывод: $out"
  fi
}

lib='version: "3"
includes:
  platform:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
    flatten: true'

# 1. Тег вызова совпадает с ref.
taskfile "$lib"
expect "тег = ref" 0 "версии совпадают" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# 2. Тег вызова не совпадает с ref: в сообщении обе версии.
taskfile "$lib"
expect "тег ≠ ref" 1 "v0.2.0" "$wf@refs/tags/v0.2.0" "$tag_peeled" "$repo" o/lib
expect "тег ≠ ref: в сообщении ref Taskfile" 1 "v0.1.0" "$wf@refs/tags/v0.2.0" "$tag_peeled" "$repo" o/lib

# 3. Include без ref.
taskfile 'version: "3"
includes:
  platform:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml
    flatten: true'
expect "include без ref" 2 "ref" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# 4. Нет include общего Taskfile (закомментированный не считается).
taskfile 'version: "3"
# taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
tasks:
  build:
    cmds: [go build ./...]'
expect "нет include" 2 "не найден" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# Нет файла Taskfile.
TF="$tmp/missing/Taskfile.yml"
expect "нет Taskfile.yml" 2 "не найден" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# 5. SSH-формы разбираются, ls-remote идёт по https.
taskfile 'version: "3"
includes:
  go:
    taskfile: git@github.com:a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
  service:
    taskfile: "ssh://git@github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0"'
expect "ssh-форма git@host: и ssh://" 0 "версии совпадают" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/svc
taskfile 'version: "3"
includes:
  go: git@github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0'
expect "ssh-форма git@host/ (короткая запись include)" 1 "v0.1.0" "$wf@refs/tags/v0.2.0" "$tag_peeled" "$repo" o/lib
: >"$tmp/ls-remote.log"
expect "ssh-форма, вызов по SHA" 0 "версии совпадают" "$wf@refs/heads/main" "$tag_peeled" "$repo" o/lib
if grep -q '^https://github.com/a1exv1/go-platform-ci.git ' "$tmp/ls-remote.log"; then
  pass "ls-remote для ssh-формы идёт по https"
else
  fail "ls-remote для ssh-формы: $(cat "$tmp/ls-remote.log")"
fi

# 6. Локальный include, тот же репозиторий (фикстуры ci).
taskfile 'version: "3"
includes:
  go:
    taskfile: ../../taskfiles/go.yml
    flatten: true'
expect "локальный include, тот же репозиторий" 0 "локальный include, проверка пропущена" \
  "$wf@refs/pull/1/merge" "$main_sha" "$repo" "$repo"

# 7. Локальный include, чужой репозиторий.
expect "локальный include, чужой репозиторий" 1 "локальный include" \
  "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# 8. Вызов по SHA: workflow_sha совпадает с коммитом тега (аннотированный тег — берётся ^{}).
taskfile "$lib"
expect "вызов по SHA = SHA тега" 0 "версии совпадают" "$wf@$tag_peeled" "$tag_peeled" "$repo" o/lib
expect "вызов по ветке = SHA тега" 0 "версии совпадают" "$wf@refs/heads/feature" "$tag_peeled" "$repo" o/lib
expect "вызов по SHA ≠ SHA тега" 1 "$main_sha" "$wf@$main_sha" "$main_sha" "$repo" o/lib

# ref — ветка: сравнивается с её SHA.
taskfile 'version: "3"
includes:
  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=main'
expect "ref — ветка, SHA совпадает" 0 "версии совпадают" "$wf@refs/heads/main" "$main_sha" "$repo" o/lib

# ref — SHA: сравнивается напрямую.
taskfile "version: \"3\"
includes:
  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=$main_sha"
expect "ref — SHA, совпадает" 0 "версии совпадают" "$wf@refs/heads/main" "$main_sha" "$repo" o/lib

# ref не найден в репозитории.
taskfile 'version: "3"
includes:
  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v9.9.9'
expect "ref не найден ls-remote" 1 "v9.9.9" "$wf@refs/heads/main" "$main_sha" "$repo" o/lib

# Сервис: go.yml и service.yml с одинаковым ref — проходит; с разными — код 1 с обоими.
taskfile 'version: "3"
includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
    flatten: true
  service:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0
    flatten: true'
expect "сервис: оба include с одним ref" 0 "версии совпадают" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/svc
taskfile 'version: "3"
includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
  service:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.1'
expect "сервис: разные ref (v0.1.0)" 1 "v0.1.0" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/svc
expect "сервис: разные ref (v0.1.1)" 1 "v0.1.1" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/svc

# Include из другого репозитория (форк), чем вызванный workflow.
taskfile 'version: "3"
includes:
  go: https://github.com/someone/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0'
expect "include из другого репозитория" 1 "someone/go-platform-ci" "$wf@refs/tags/v0.1.0" "$tag_peeled" "$repo" o/lib

# Неверное число аргументов.
out=$("$script" a b c 2>&1) && rc=0 || rc=$?
if [ "$rc" -eq 2 ]; then pass "неверное число аргументов -> код 2"; else fail "неверное число аргументов: код $rc"; fi

if [ "$fails" -gt 0 ]; then echo "провалено: $fails"; exit 1; fi
echo "OK"
