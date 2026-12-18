#!/bin/sh
# Печатает путь или URL эталона golangci/base.yml по значению {{.TASKFILE}}
# (адрес taskfiles/go.yml, как его подключил потребитель).
# Код 0 — успех; код 2 — неподдерживаемый вид адреса (сообщение в stderr).
#
# Тело функции между маркерами продублировано в задаче lint-config
# (taskfiles/go.yml): удалённый Taskfile не может вызвать файл из ci.
# Совпадение блоков проверяет scripts/test/golangci-base-url_test.sh.
set -eu

# >>> golangci-base-url
golangci_base_url() {
  in=$1
  case "$in" in
  *://* | git@*) ;;
  *)
    # Локальный путь: <каталог taskfile>/../golangci/base.yml, абсолютный.
    case "$in" in
    /*) p=$in ;;
    *) p="$PWD/$in" ;;
    esac
    d=${p%/*}
    if up=$(cd "$d/.." 2>/dev/null && pwd); then
      echo "$up/golangci/base.yml"
    else
      echo "${d%/*}/golangci/base.yml"
    fi
    return 0
    ;;
  esac
  case "$in" in
  https://raw.githubusercontent.com/*/*/*/*)
    # Ref уже в пути: .../O/R/<ref>/<каталог>/go.yml.
    d=${in%%\?*}
    d=${d%/*}
    echo "${d%/*}/golangci/base.yml"
    return 0
    ;;
  esac
  case "$in" in
  *'?ref='* | *'&ref='*) ;;
  *)
    echo "golangci-base-url: в адресе нет ref ($in): укажите ?ref=vX.Y.Z в include Taskfile" >&2
    return 2
    ;;
  esac
  case "$in" in
  https://github.com/*) rest=${in#https://github.com/} ;;
  git@github.com:*) rest=${in#git@github.com:} ;;
  git@github.com/*) rest=${in#git@github.com/} ;;
  *)
    echo "golangci-base-url: неподдерживаемый источник ($in): ожидается github.com или raw.githubusercontent.com" >&2
    return 2
    ;;
  esac
  case "$rest" in
  *//*) ;;
  *)
    echo "golangci-base-url: неподдерживаемый адрес ($in): ожидается <repo>.git//<путь>?ref=vX.Y.Z" >&2
    return 2
    ;;
  esac
  repo=${rest%%//*}
  repo=${repo%.git}
  sub=${rest#*//}
  sub=${sub%%\?*}
  ref=${in#*[?&]ref=}
  ref=${ref%%&*}
  # Каталог эталона — соседний с каталогом taskfile: taskfiles/go.yml -> golangci/base.yml.
  sub=${sub%/*}
  case "$sub" in
  */*) sub="${sub%/*}/" ;;
  *) sub="" ;;
  esac
  echo "https://raw.githubusercontent.com/$repo/$ref/${sub}golangci/base.yml"
}
# <<< golangci-base-url

if [ $# -ne 1 ]; then
  echo "использование: $0 <taskfile-ref>" >&2
  exit 2
fi
golangci_base_url "$1"
