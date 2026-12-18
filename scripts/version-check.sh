#!/usr/bin/env bash
# Сверяет версию вызванного reusable workflow go-platform-ci с ?ref= в include
# общих Taskfile (taskfiles/go.yml, taskfiles/service.yml) в Taskfile.yml потребителя.
#
# Использование:
#   version-check.sh <workflow_ref> <workflow_sha> <workflow_repository> <caller_repository> <taskfile_path>
# Аргументы в workflow — job.workflow_ref, job.workflow_sha, job.workflow_repository,
# github.repository и путь к Taskfile.yml.
#
# Правила:
#   - все найденные include общих Taskfile должны указывать на один репозиторий и один ref;
#   - workflow вызван по тегу (…@refs/tags/vX.Y.Z) — тег сравнивается с ref строкой;
#   - вызван по SHA или ветке — workflow_sha сравнивается с коммитом, на который указывает ref
#     (git ls-remote по https; команду подменяет переменная GIT_LS_REMOTE, например в тестах);
#   - локальный include (путь без схемы) допустим только в самом репозитории workflow.
#
# Коды: 0 — версии совпадают или локальный include пропущен; 1 — расхождение;
#       2 — неверные аргументы, нет Taskfile, include не найден или в нём нет ref.
set -eu

if [ "$#" -ne 5 ]; then
  echo "использование: $0 <workflow_ref> <workflow_sha> <workflow_repository> <caller_repository> <taskfile_path>" >&2
  exit 2
fi

workflow_ref=$1
workflow_sha=$2
workflow_repo=$3
caller_repo=$4
taskfile=$5

lower() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]'; }

if [ ! -f "$taskfile" ]; then
  echo "version-check: $taskfile не найден" >&2
  exit 2
fi

# Адреса include: все значения, оканчивающиеся на taskfiles/go.yml или taskfiles/service.yml
# (с необязательным ?query), в незакомментированных строках.
includes=$(grep -v '^[[:space:]]*#' "$taskfile" |
  grep -oE "[^[:space:]\"']*taskfiles/(go|service)\.yml(\?[^[:space:]\"'#]*)?" || true)
if [ -z "$includes" ]; then
  echo "version-check: include taskfiles/go.yml или taskfiles/service.yml в $taskfile не найден" >&2
  exit 2
fi

local_n=0
remote_n=0
inc_repo=""
inc_ref=""
first=""
while IFS= read -r inc; do
  case "$inc" in
  *://* | git@*) ;;
  *)
    local_n=$((local_n + 1))
    continue
    ;;
  esac
  remote_n=$((remote_n + 1))

  # Репозиторий: O/R из https://github.com/O/R.git//…, git@github.com:O/R.git//…,
  # git@github.com/O/R.git//…, ssh://git@github.com/O/R.git//….
  case "$inc" in
  https://github.com/*) rest=${inc#https://github.com/} ;;
  ssh://git@github.com/*) rest=${inc#ssh://git@github.com/} ;;
  git@github.com:*) rest=${inc#git@github.com:} ;;
  git@github.com/*) rest=${inc#git@github.com/} ;;
  *)
    echo "version-check: неподдерживаемый адрес include ($inc): ожидается github.com/<owner>/<repo>.git//taskfiles/<файл>.yml?ref=<версия>" >&2
    exit 2
    ;;
  esac
  case "$rest" in
  *//*) ;;
  *)
    echo "version-check: неподдерживаемый адрес include ($inc): ожидается <repo>.git//taskfiles/<файл>.yml?ref=<версия>" >&2
    exit 2
    ;;
  esac
  repo=${rest%%//*}
  repo=${repo%.git}

  case "$inc" in
  *'?ref='* | *'&ref='*) ;;
  *)
    echo "version-check: в include нет ref ($inc): укажите ?ref=vX.Y.Z" >&2
    exit 2
    ;;
  esac
  ref=${inc#*[?&]ref=}
  ref=${ref%%&*}
  if [ -z "$ref" ]; then
    echo "version-check: пустой ref в include ($inc)" >&2
    exit 2
  fi

  if [ -z "$first" ]; then
    first=$inc inc_repo=$repo inc_ref=$ref
  elif [ "$(lower "$repo")" != "$(lower "$inc_repo")" ] || [ "$ref" != "$inc_ref" ]; then
    echo "version-check: include общих Taskfile расходятся: $first и $inc — укажите один репозиторий и один ref" >&2
    exit 1
  fi
done <<EOF
$includes
EOF

if [ "$remote_n" -eq 0 ]; then
  if [ "$(lower "$workflow_repo")" = "$(lower "$caller_repo")" ]; then
    echo "version-check: локальный include, проверка пропущена ($caller_repo — репозиторий workflow)"
    exit 0
  fi
  echo "version-check: локальный include допустим только в $workflow_repo, а вызов из $caller_repo; подключите https://github.com/$workflow_repo.git//taskfiles/<файл>.yml?ref=<версия>" >&2
  exit 1
fi
if [ "$local_n" -gt 0 ]; then
  echo "version-check: в $taskfile смешаны локальный и удалённый include общих Taskfile" >&2
  exit 1
fi

if [ "$(lower "$inc_repo")" != "$(lower "$workflow_repo")" ]; then
  echo "version-check: Taskfile подключает $inc_repo, а workflow вызван из $workflow_repo" >&2
  exit 1
fi

wf_at=${workflow_ref#*@}
case "$wf_at" in
refs/tags/*)
  tag=${wf_at#refs/tags/}
  if [ "$tag" = "$inc_ref" ]; then
    echo "version-check: версии совпадают ($tag)"
    exit 0
  fi
  echo "version-check: версии расходятся: workflow $tag, Taskfile ref=$inc_ref — поднимите обе ссылки на go-platform-ci вместе" >&2
  exit 1
  ;;
esac

# Вызов по SHA или ветке: сравниваются коммиты.
if printf '%s' "$inc_ref" | grep -Eq '^[0-9a-f]{40}$'; then
  ref_sha=$inc_ref
else
  url="https://github.com/$inc_repo.git"
  ls_remote=${GIT_LS_REMOTE:-git ls-remote}
  # shellcheck disable=SC2086 # GIT_LS_REMOTE — команда с аргументами.
  out=$($ls_remote "$url" "refs/tags/$inc_ref" "refs/tags/$inc_ref^{}" "refs/heads/$inc_ref") || {
    echo "version-check: git ls-remote $url не выполнился" >&2
    exit 1
  }
  pick() { printf '%s\n' "$out" | awk -F'\t' -v r="$1" '$2 == r {print $1; exit}'; }
  ref_sha=$(pick "refs/tags/$inc_ref^{}")
  [ -n "$ref_sha" ] || ref_sha=$(pick "refs/tags/$inc_ref")
  [ -n "$ref_sha" ] || ref_sha=$(pick "refs/heads/$inc_ref")
  if [ -z "$ref_sha" ]; then
    echo "version-check: ref=$inc_ref не найден в $url (workflow $wf_at, $workflow_sha)" >&2
    exit 1
  fi
fi

if [ "$ref_sha" = "$workflow_sha" ]; then
  echo "version-check: версии совпадают (ref=$inc_ref, $ref_sha)"
  exit 0
fi
echo "version-check: версии расходятся: workflow $wf_at ($workflow_sha), Taskfile ref=$inc_ref ($ref_sha)" >&2
exit 1
