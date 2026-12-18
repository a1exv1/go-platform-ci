# go-platform-ci

Общие CI-материалы для репозиториев платформы `go-platform-*`: CLI `platform-ci`, Taskfile-модули, эталонная конфигурация golangci-lint, пресеты Renovate и переиспользуемые workflows GitHub Actions. Один репозиторий задаёт то, что должно одинаково обновляться в библиотеках и сервисах.

Логика платформы (сборка конфига линтера, сверка версий, проверки выпуска) живёт в CLI `platform-ci` и Taskfile, а не в синтаксисе конкретного CI: workflows GitHub только организуют задачи. Сами репозитории платформы хостятся на GitHub, но платформа рассчитана и на проекты в GitLab: CLI понимает окружение и адреса обоих.

Потребители закрепляют полную версию `vX.Y.Z` во всех трёх местах: вызов workflow (`@v0.2.0`), include Taskfile (`?ref=v0.2.0`) и пресет Renovate (`#v0.2.0`). Плавающих тегов нет. Ломающие изменения выходят только в новой мажорной версии (до `v1` — в минорной) и записываются в [CHANGELOG](CHANGELOG.md).

Входы и выходы workflow, имена задач Taskfile и имена пресетов — публичный контракт. Публичный контракт также — подкоманды `platform-ci`, имена правил depguard эталона (`hygiene`, `golden-*`) и переменные Taskfile. Решения и замеры v0.1 — в [ADR 0002](docs/adr/0002-implementation-v0.1.md), доставка CLI и решения v0.2 — в [ADR 0003](docs/adr/0003-cli-delivery.md), проверенный стек — в [ADR 0001](docs/adr/0001-verified-stack.md).

| Каталог | Что внутри |
|---|---|
| `.github/workflows/` | `go-library.yml`, `go-service.yml`, `release.yml`, `platform-upgrade.yml` — для потребителей; `ci.yml`, `release-ci.yml` — для самого репозитория |
| `taskfiles/` | `go.yml` — общие задачи Go; `service.yml` — задачи сервиса |
| `cmd/platform-ci/`, `internal/` | CLI `platform-ci` (Go-модуль в корне репозитория) |
| `golangci/` | эталон golangci-lint в двух слоях (`hygiene.yml`, `golden-path.yml`), встроенный в CLI (`embed.go`) |
| `renovate/` | пресеты `default`, `library`, `service`, `template` |
| `internal/fixtures/` | интеграционные тесты taskfiles на фикстурах и пресетов Renovate |
| `scripts/test/` | `workflows_test.sh` — статические проверки workflows |
| `tests/` | фикстуры: библиотека `go-library` и сервис `go-service` |

## Подключение библиотеки

### `.github/workflows/ci.yml`

```yaml
name: ci

on:
  pull_request:
  push:
    branches: [main]
  schedule:
    - cron: "17 4 * * *" # ежедневно только vuln

permissions: {}

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}

jobs:
  ci:
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.2.0
    permissions:
      contents: read
      security-events: write # SARIF golangci-lint в code scanning
```

Файл называется `ci.yml` и запускается по `push` в `main`: `release.yml` проверяет именно его последний запуск на коммите (имя меняется входом `ci-workflow`).

### `.github/workflows/release.yml`

```yaml
name: release

on:
  workflow_dispatch:
    inputs:
      version:
        description: Версия vX.Y.Z
        type: string
        required: true

permissions: {}

jobs:
  release:
    uses: a1exv1/go-platform-ci/.github/workflows/release.yml@v0.2.0
    permissions:
      contents: write # тег и GitHub Release (получает только задача publish)
      actions: write # результат CI на коммите; запуск workflow на теге (только задача publish)
    with:
      version: ${{ inputs.version }}
```

`actions: write` вызывающая задача выдаёт всегда, даже без `dispatch-workflow`: задача `publish` запрашивает это право статически, а права во вложенном вызове можно только сузить.

Как выпускать и какие настройки нужны репозиторию — в разделе [Выпуск](#выпуск).

### `Taskfile.yml`

```yaml
version: "3"

includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0
    flatten: true # задачи доступны как task lint, task test

tasks: {} # свои задачи репозитория, если нужны
```

`?ref=` — только тег. SHA не подходит: Task клонирует ref с `depth=1`, и коммит по SHA не находится (проверено, ADR 0002). Include обязан быть git-адресом с `?ref=`: из него задача `ci-install` берёт версию CLI `platform-ci` и ставит её в `.bin/` (`go install …/cmd/platform-ci@<ref>`). Версия в `?ref=` должна совпадать с версией вызова workflow — это проверяет задача `version-check`.

Для CLI нужен Go 1.26 или новее: он собирается из исходников той же версии `ci`.

### `.golangci.local.yml`

Локальная часть конфига golangci-lint. Задача `lint-config` (CLI `platform-ci`) сливает встроенный эталон той же версии `ci` с этим файлом (словари — вглубь, списки дописываются, скаляры перекрываются) и пишет результат в `.golangci.yml`. Сеть не нужна. Сам `.golangci.yml` не редактируется и не коммитится. Если файла нет, используется только эталон.

```yaml
# Локальные правила golangci-lint: дописываются к эталону platform-ci.
# Имена правил depguard — с префиксом local-, чтобы не пересечься с правилами эталона.
linters:
  settings:
    depguard:
      rules:
        local-domain-no-transport:
          files:
            - "**/domain/**/*.go"
            - "!$test"
          deny:
            - pkg: net/http
              desc: домен не зависит от транспорта
```

Эталон состоит из двух слоёв. Правила depguard в нём названы и составляют публичный контракт:

| Правило | Слой | Что запрещает |
|---|---|---|
| `hygiene` | гигиена | `github.com/pkg/errors`, `go.uber.org/atomic`, `math/rand` (есть `math/rand/v2`), `go.uber.org/automaxprocs` |
| `golden-di` | профиль золотого пути | `github.com/google/wire`, `go.uber.org/fx`, `go.uber.org/dig`, `github.com/samber/do` |
| `golden-config` | профиль | `github.com/spf13/viper` |
| `golden-grpc` | профиль | `google.golang.org/grpc`, `go.opentelemetry.io/contrib/exporters/autoexport`, gRPC-экспортёры OTLP (`otlptracegrpc`, `otlpmetricgrpc`, `otlploggrpc`) |
| `golden-logging` | профиль | `go.uber.org/zap`, `github.com/sirupsen/logrus`, `github.com/rs/zerolog` |

Остальное в эталоне (набор линтеров, исключения, форматтеры) — гигиена без выключателя. Проект вне платформы отключает правило значением `null`:

```yaml
linters:
  settings:
    depguard:
      rules:
        golden-grpc: null
```

- `null` допустим только у `linters.settings.depguard.rules.<имя>`, где имя из таблицы; на любом другом ключе или на неизвестном имени `lint-config` падает со списком допустимых имён.
- Модуль платформы (путь из `go.mod` начинается с `PLATFORM_MODULE_PREFIX`, по умолчанию `github.com/a1exv1/go-platform-`) отключать правила не может.
- Отключённые правила `lint-config` печатает при каждой сборке: `lint-config: отключены правила профиля: golden-grpc`.
- Если отключены все правила и локальных нет, depguard выключается целиком: без правил он разрешил бы только стандартную библиотеку.
- `goimports.local-prefixes`: для модуля платформы — `github.com/a1exv1/go-platform`, для остальных — путь модуля из `go.mod`; задаётся переменной `GOIMPORTS_LOCAL_PREFIX`.

### `renovate.json`

```json
{
  "$schema": "https://docs.renovatebot.com/renovate-schema.json",
  "extends": ["github>a1exv1/go-platform-ci//renovate/library#v0.2.0"]
}
```

Пресеты лежат в каталоге `renovate/`, поэтому путь — `//renovate/<имя>`, а тег — после `#`. Нужно приложение [Mend Renovate](https://github.com/apps/renovate) на репозитории.

### `.gitignore`

```gitignore
.bin/
.golangci.yml
coverage.out
report.xml
golangci.sarif
.task/
```

`.bin/` — `platform-ci`, golangci-lint и служебные файлы, `.golangci.yml` — результат `lint-config`, `coverage.out` и `report.xml` — результат `task test`, `golangci.sarif` — отчёт `lint` в CI, `.task/` — кеш удалённых Taskfile.

Ещё нужен `LICENSE` (MIT). `tools/go.mod` не нужен: версии инструментов задаёт общий Taskfile.

## Подключение сервиса

Всё как у библиотеки, но с `go-service.yml`, `taskfiles/service.yml` и пресетом `service`. Кроме того, в сервисе лежат `.go-arch-lint.yml`, `buf.yaml`, `.platform.yaml`, главный пакет в `./cmd/<имя>/` и workflow `platform-upgrade`.

### `.github/workflows/ci.yml`

```yaml
name: ci

on:
  pull_request:
  push:
    branches: [main]
  schedule:
    - cron: "17 4 * * *" # ежедневно только vuln
  workflow_dispatch: # обязателен: release.yml запускает CI на теге выпуска

permissions: {}

concurrency:
  group: ${{ github.workflow }}-${{ github.ref }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}

jobs:
  ci:
    uses: a1exv1/go-platform-ci/.github/workflows/go-service.yml@v0.2.0
    permissions:
      contents: read
      security-events: write # SARIF golangci-lint в code scanning
      packages: write # публикация образа в ghcr.io (получает только задача image-publish)

  # Точка расширения для деплоя:
  # deploy:
  #   needs: ci
  #   if: needs.ci.outputs.image != ''
  #   ... образ: ${{ needs.ci.outputs.image }}, версия: ${{ needs.ci.outputs.version }}
```

`packages: write` вызывающая задача выдаёт всегда: права во вложенном вызове можно только сузить, иначе вызов не стартует. Внутри `go-service.yml` это право получает только задача `image-publish`, и только при публикации (push или `workflow_dispatch` по `main` или тегу `v*`). PR, в том числе из форков, образ только собирают.

На push в `main` публикуется образ с версией `main-<короткий SHA>`. Образ `vX.Y.Z` публикует запуск CI на теге выпуска. `push: tags` для этого не годится: тег создаёт `release.yml` токеном `GITHUB_TOKEN`, а события от этого токена новых запусков не создают, кроме `workflow_dispatch` и `repository_dispatch` (документация GitHub, «Triggering a workflow from a workflow»). Поэтому `release.yml` сервиса вызывается с `dispatch-workflow: ci.yml` и сам запускает `ci.yml` на новом теге; CI проходит все проверки и публикует `ghcr.io/<owner>/<repo>:vX.Y.Z`.

### `.github/workflows/release.yml`

Как у библиотеки, плюс вход `dispatch-workflow`:

```yaml
jobs:
  release:
    uses: a1exv1/go-platform-ci/.github/workflows/release.yml@v0.2.0
    permissions:
      contents: write # тег и GitHub Release (получает только задача publish)
      actions: write # результат CI на коммите; запуск ci.yml на теге (только задача publish)
    with:
      version: ${{ inputs.version }}
      dispatch-workflow: ci.yml # CI на теге публикует образ vX.Y.Z
```

### `Taskfile.yml`

```yaml
version: "3"

includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0
    flatten: true
  service:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.2.0
    flatten: true

tasks: {}
```

Оба файла подключаются напрямую и одной версии. `service.yml` не включает `go.yml` сам: во вложенном удалённом include Task запускает задачи `go.yml` не в каталоге сервиса (ADR 0002).

### `.github/workflows/platform-upgrade.yml` (по желанию)

```yaml
name: platform-upgrade

on:
  schedule:
    - cron: "0 6 * * 1"
  workflow_dispatch:

permissions: {}

jobs:
  upgrade:
    uses: a1exv1/go-platform-ci/.github/workflows/platform-upgrade.yml@v0.2.0
    permissions:
      contents: read
```

В v0.1 это заглушка: читает `template:` из `.platform.yaml`, сравнивает с последним релизом шаблона и пишет в сводку задачи, если доступна новая версия. PR не открывает.

### Остальное

- `.golangci.local.yml`, `.gitignore`, `LICENSE` — как у библиотеки.
- `renovate.json`:

  ```json
  {
    "$schema": "https://docs.renovatebot.com/renovate-schema.json",
    "extends": ["github>a1exv1/go-platform-ci//renovate/service#v0.2.0"]
  }
  ```

- `.platform.yaml` — верхнеуровневая строка `template: vX.Y.Z` (версия шаблона, из которого создан сервис).
- Пакет версии сборки: по умолчанию ldflags пишут версию и коммит в переменные `version` и `commit` пакета `github.com/a1exv1/go-platform-core/buildinfo`. Другой пакет задаётся входом `buildinfo-package`.

## Первый запуск удалённого Taskfile

- При первом запуске (и после каждого изменения удалённого файла, например при смене `?ref=`) Task спрашивает, доверять ли удалённому Taskfile. Ответ «нет» завершает `task` с кодом 104.
- Чтобы не отвечать на вопрос, доверие можно дать хосту: `task --trusted-hosts github.com lint`. Так делают workflows `ci`. Флаг `--yes` шире (соглашается на любые вопросы), поэтому в CI не используется.
- Скачанные Taskfile кешируются в `.task/` в корне репозитория. Без сети: `task --offline lint` берёт их из кеша.
- Эталон golangci-lint встроен в CLI `platform-ci`. После первой установки (`.bin/platform-ci` и `.bin/golangci-lint`) `task --offline lint` работает без сети, в том числе с `GOPROXY=off`. Первая установка CLI — `go install` с `proxy.golang.org`, около 5–7 секунд (замеры — ADR 0003).

## Установка `task`

Нужен Task v3.53.0 или новее (удалённые Taskfile включены по умолчанию); в CI — v3.55.0.

```sh
# без установки, нужной версии
go run github.com/go-task/task/v3/cmd/task@v3.55.0 lint

# или установить
go install github.com/go-task/task/v3/cmd/task@v3.55.0
brew install go-task # macOS, пакетный менеджер
```

В CI `task` ставит `go-task/setup-task`, версию задаёт вход `task-version`.

## Локальный Docker

`task test-integration` (testcontainers) и `task image` (ko) обращаются к Docker по `DOCKER_HOST` или по `/var/run/docker.sock`; контекст `docker context` они не читают. На раннерах GitHub сокет стандартный. Если локальный Docker слушает другой сокет, например OrbStack:

```sh
export DOCKER_HOST=unix://$HOME/.orbstack/run/docker.sock
```

testcontainers запускает служебный контейнер ryuk, который убирает контейнеры тестов. После прогона он какое-то время остаётся запущенным — это нормально.

## CLI `platform-ci`

Ставится в `.bin/` задачами `ci-install` и `ci-install-service`. Коды выхода: 0 — успех, 1 — найдено расхождение или проблема, 2 — неверные аргументы или входные файлы. Сообщения — с префиксом `<подкоманда>: `. Флаги каждой подкоманды — `platform-ci <подкоманда> -h`.

| Подкоманда | Что делает |
|---|---|
| `lint-config` | собирает `.golangci.yml` из встроенного эталона и `.golangci.local.yml` |
| `version-check` | сверяет версию вызванного адаптера CI с `?ref=` include общих Taskfile |
| `release-check` | проверка перед выпуском: CHANGELOG, теги, модуль в `proxy.golang.org` по SHA (вне CI — `HEAD` рабочей копии) |
| `release-notes` | текст раздела версии из CHANGELOG |
| `platform-upgrade` | версия шаблона в `.platform.yaml` против последней |
| `env` | окружение CI строками `KEY=value` |
| `version` | версия `platform-ci` |

`platform-ci env` печатает ключи в постоянном порядке; имена и значения — публичный контракт. Префикс `PLATFORM_CI_` не пересекается с пространствами `CI_*` (GitLab) и `GITHUB_*` (GitHub).

| Ключ | Значение |
|---|---|
| `PLATFORM_CI_HOST` | `github` (`GITHUB_ACTIONS=true`), `gitlab` (`GITLAB_CI=true`) или `local` |
| `PLATFORM_CI_SERVER_URL` | адрес сервера: `GITHUB_SERVER_URL` или `CI_SERVER_URL`; вне CI пусто |
| `PLATFORM_CI_REPOSITORY` | `owner/repo` (`GITHUB_REPOSITORY`) или путь проекта (`CI_PROJECT_PATH`) |
| `PLATFORM_CI_BRANCH` | ветка; в PR/MR — исходная ветка (`GITHUB_HEAD_REF`, `CI_MERGE_REQUEST_SOURCE_BRANCH_NAME`); у тега пусто |
| `PLATFORM_CI_TAG` | имя тега, если запуск по тегу; иначе пусто |
| `PLATFORM_CI_SHA` | SHA коммита запуска |
| `PLATFORM_CI_IS_PR` | `true` или `false` (строчными): запуск в PR (`pull_request`, `pull_request_target`) или MR (`CI_MERGE_REQUEST_IID`) |
| `PLATFORM_CI_BASE_BRANCH` | целевая ветка PR/MR (`GITHUB_BASE_REF`, `CI_MERGE_REQUEST_TARGET_BRANCH_NAME`); иначе пусто |

## Задачи Taskfile

### `taskfiles/go.yml`

| Задача | Что делает |
|---|---|
| `lint` | `lint-install` и `lint-config`, затем `.bin/golangci-lint run ./...`; `LINT_ARGS` дописываются к команде |
| `lint-install` | ставит golangci-lint `GOLANGCI_LINT_VERSION` в `./.bin` официальным скриптом `install.sh` из тега той же версии (пропускается, если нужная версия уже стоит) |
| `lint-config` | собирает `.golangci.yml` из встроенного эталона и `.golangci.local.yml` (`platform-ci lint-config`, без сети) |
| `ci-install` | ставит `platform-ci` в `./.bin`: при удалённом include — `go install` версии из `?ref=`, при локальном — `go build` из рабочей копии; один раз за запуск `task`, запись атомарная |
| `version-check` | `platform-ci version-check`: версия вызванного адаптера CI = `?ref=` include общих Taskfile; переменные `WORKFLOW_REF`, `WORKFLOW_SHA` (обязательны), `ALLOWED_REPOS` |
| `release-check` | `platform-ci release-check`: CHANGELOG, теги и модуль в `proxy.golang.org` по SHA коммита; переменные `VERSION`, `TAGS_FILE` (обязательны), `SHA`, `REPO_URL`, `RELEASE_PROXY_CHECK` |
| `release-notes` | `platform-ci release-notes`: текст раздела версии из `CHANGELOG.md` в stdout; переменная `VERSION` |
| `test` | юнит-тесты с `-race` через gotestsum: `report.xml` (JUnit), `coverage.out` и строка `total:` |
| `test-integration` | интеграционные тесты (`-tags integration`, файлы `*_integration_test.go`) |
| `cover` | покрытие по функциям (нужен `coverage.out` от `test`) |
| `vuln` | govulncheck по модулю (и по `tools/go.mod`, если есть); код 3 при находке |
| `tidy` | `go mod tidy` (и в `tools/`, если есть) |
| `tidy-check` | `go mod tidy -diff`: падает, если tidy что-то меняет |
| `generate-check` | `go generate ./...`, затем падает, если изменились отслеживаемые файлы или появились новые |
| `deps-outdated` | какие зависимости можно обновить (`go list -m -u all`) |
| `has-integration` | печатает `true`/`false` — есть ли `*_integration_test.go`; код всегда 0 |

| Переменная | Значение в v0.2.0 | Назначение |
|---|---|---|
| `GOTESTSUM_VERSION` | `v1.13.0` | версия gotestsum |
| `GOVULNCHECK_VERSION` | `v1.11.0` | версия govulncheck |
| `GOLANGCI_LINT_VERSION` | `v2.16.0` | версия golangci-lint |
| `LINT_ARGS` | пусто | дополнительные аргументы golangci-lint, например `task lint LINT_ARGS=--fix` |
| `PLATFORM_MODULE_PREFIX` | `github.com/a1exv1/go-platform-` | префикс путей модулей платформы: им нельзя отключать правила эталона |
| `GOIMPORTS_LOCAL_PREFIX` | пусто | `goimports.local-prefixes`; пусто — `github.com/a1exv1/go-platform` для модуля платформы, иначе путь модуля |
| `RELEASE_PROXY_CHECK` | `true` | `false` — не проверять модуль в `proxy.golang.org` (приватные репозитории) |

Задачи выполняются с `GOTOOLCHAIN=local`. Инструменты запускаются как `go run <пакет>@<версия>`; версии поднимает Renovate в `ci`, потребитель получает их с новой версией `ci`. Переменные передаются в командной строке: `task lint GOIMPORTS_LOCAL_PREFIX=example.com`.

### `taskfiles/service.yml`

| Задача | Что делает |
|---|---|
| `arch-lint` | `go-arch-lint check` по `.go-arch-lint.yml` |
| `proto-lint` | `buf lint` по `buf.yaml` |
| `proto-breaking` | `buf breaking --against "$BUF_AGAINST"` (по умолчанию `.git#branch=main`) |
| `image` | образ ko главного пакета; последняя строка stdout — ссылка на образ |
| `platform-upgrade` | `platform-ci platform-upgrade`: версия шаблона в `.platform.yaml` против `LATEST`; печатает `current=… latest=… upgrade=true\|false` (без `LATEST` — только `current=…`) |
| `ci-install-service` | то же, что `ci-install` из `go.yml`: одноимённые задачи двух include с `flatten` Task не допускает |

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `GO_ARCH_LINT_VERSION` | `v1.19.3` | версия go-arch-lint |
| `BUF_VERSION` | `v1.76.0` | версия buf |
| `KO_VERSION` | `v0.19.2` | версия ko |
| `KO_BASE_IMAGE` | `gcr.io/distroless/static-debian13:nonroot` | базовый образ |
| `BUF_AGAINST` | `.git#branch=main` | с чем сравнивает `proto-breaking` |
| `MAIN_PACKAGE` | единственный каталог в `./cmd/` | главный пакет образа; если каталогов не один — ошибка с подсказкой |
| `BUILDINFO_PACKAGE` | `github.com/a1exv1/go-platform-core/buildinfo` | пакет, в `version` и `commit` которого ldflags пишут версию и коммит |
| `VERSION` | `git describe --tags --always --dirty` | версия сборки |
| `COMMIT` | `git rev-parse HEAD` | коммит сборки |
| `IMAGE_REPO` | `ko.local/<имя пакета>` при `PUSH=false` | репозиторий образа; при `PUSH=true` обязателен |
| `PUSH` | `false` | `false` — загрузить в локальный Docker, `true` — опубликовать |
| `KO_ARGS` | пусто | дополнительные аргументы `ko build`, например `--tags=…`, `--image-label=…` |
| `LATEST`, `PLATFORM_FILE` | пусто, `.platform.yaml` | для `platform-upgrade` |

`image` собирает с `CGO_ENABLED=0` под `linux/amd64` (платформа ko по умолчанию).

## Workflows: входы и выходы

Типы входов GitHub — только `string`, `number`, `boolean`, поэтому матрица Go передаётся строкой JSON. Входы с пометкой «служебный» нужны для проверок самого `ci`; потребителям они не нужны.

### `go-library.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `go-versions` | string | `""` | матрица Go для `test`, строка JSON-массива; пусто — `["1.26.12","1.27.5"]` (`GO_OLDSTABLE`, `GO_STABLE` в workflow) |
| `go-version` | string | `""` | версия Go для остальных задач; пусто — `1.27.5` (`GO_STABLE`) |
| `working-directory` | string | `"."` | каталог модуля относительно корня репозитория |
| `task-version` | string | `"3.55.0"` | версия Task |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |
| `schedule-only` | boolean | `false` | служебный: вести себя как запуск по расписанию (только `vuln`) |
| `artifact-prefix` | string | `""` | служебный: префикс имён артефактов |

Выходов нет.

| Задача | Что делает | Права |
|---|---|---|
| `setup` | вычисляет версии Go и проверяет входы | нет |
| `version-check` | `task version-check`: версия вызова workflow = `?ref=` общих Taskfile в `Taskfile.yml`; допустимый адрес `ci` — `github.server_url`/`job.workflow_repository` | `contents: read` |
| `lint` | `task lint`, SARIF в code scanning (кроме PR из форков) | `contents: read`, `security-events: write` |
| `tidy` | `task tidy-check` | `contents: read` |
| `generate` | `task generate-check` | `contents: read` |
| `test (go X)` | `task test` по матрице; итог и покрытие — в сводку задачи, `report.xml` — артефактом `junit-go<версия>` | `contents: read` |
| `integration` | `task test-integration`, если есть `*_integration_test.go`; иначе успешно без тестов | `contents: read` |
| `vuln` | `task vuln` | `contents: read` |

По расписанию (`schedule`) выполняется только `vuln`. Устаревшие запуски отменяются только в PR.

### `go-service.yml`

Всё из `go-library.yml` (задача `library` вызывает его из того же коммита `ci`), плюс `arch-lint`, `proto`, `image`/`image-publish`.

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `go-versions` | string | `""` | как в `go-library.yml` |
| `go-version` | string | `""` | как в `go-library.yml` |
| `working-directory` | string | `"."` | как в `go-library.yml` |
| `task-version` | string | `"3.55.0"` | как в `go-library.yml` |
| `trusted-hosts` | string | `github.com` | как в `go-library.yml` |
| `main-package` | string | `""` | главный пакет образа, например `./cmd/app`; пусто — единственный каталог в `./cmd/` |
| `buildinfo-package` | string | `"github.com/a1exv1/go-platform-core/buildinfo"` | пакет для ldflags `version` и `commit` |
| `image-name` | string | `""` | имя образа после `ghcr.io/<owner>/`; пусто — имя репозитория |
| `publish` | boolean | `true` | публиковать образ при push или `workflow_dispatch` по `main` и тегам `v*` |
| `schedule-only` | boolean | `false` | служебный, как в `go-library.yml` |
| `artifact-prefix` | string | `""` | служебный, как в `go-library.yml` |

| Выход | Значение |
|---|---|
| `image` | опубликованный образ `ghcr.io/<owner>/<image-name>@sha256:…`; пусто, если не публиковали |
| `version` | версия сборки: имя тега или `<ветка>-<7 символов SHA>` |

| Задача | Что делает | Права |
|---|---|---|
| `library` | вызов `go-library.yml` со всеми входами | `contents: read`, `security-events: write` |
| `setup` | версия Go, версия сборки, имя образа, решение о публикации | нет |
| `arch-lint` | `task arch-lint` | `contents: read` |
| `proto` | `task proto-lint`; в PR — `task proto-breaking` против целевой ветки (пропускается с notice, если в ней ещё нет `.proto`) | `contents: read` |
| `image` | сборка без публикации, когда публикация не положена | `contents: read` |
| `image-publish` | публикация в `ghcr.io` после успеха `library`, `arch-lint`, `proto` | `contents: read`, `packages: write` |

Тег образа — версия сборки, метки OCI: `org.opencontainers.image.source`, `.revision`, `.version`. Образ — только `linux/amd64`.

### `release.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `version` | string | обязателен | версия выпуска `vX.Y.Z` |
| `ci-workflow` | string | `ci.yml` | файл workflow CI, чей последний запуск по push в `main` на коммите должен быть успешным |
| `environment` | string | `release` | окружение задачи `publish` |
| `dispatch-workflow` | string | `""` | файл workflow (с `on: workflow_dispatch`), который запускается на новом теге, например `ci.yml` у сервиса; пусто — не запускать |
| `proxy-check` | boolean | `true` | до создания тега `proxy.golang.org` должен отдать модуль по SHA коммита; `false` — для приватных репозиториев |
| `go-version` | string | `""` | версия Go для `platform-ci`; пусто — директива `go` из `go.mod` |
| `task-version` | string | `"3.55.0"` | версия Task |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |

Проверки — задачи `release-check` и `release-notes` общего Taskfile, то есть CLI той версии `ci`, что в `?ref=` Taskfile репозитория.

Выходов нет. Задачи: `check` (`contents: read`, `actions: read`) и `publish` (`contents: write`, `actions: write`, в окружении `environment`).

### `platform-upgrade.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `template-repository` | string | `a1exv1/go-platform-template` | репозиторий шаблона, чей последний релиз сравнивается с `.platform.yaml` |
| `new-version` | string | `""` | версия генератора (пока не используется) |
| `token-source` | string | `github-token` | источник токена; в v0.1 — только `github-token` |
| `working-directory` | string | `.` | каталог сервиса с `.platform.yaml` и `Taskfile.yml` |
| `go-version` | string | `""` | версия Go для `platform-ci`; пусто — директива `go` из `go.mod` сервиса |
| `task-version` | string | `"3.55.0"` | версия Task |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |

Выходов нет. Задача `upgrade` (`contents: read`). Нет `.platform.yaml` или поля `template` — ошибка; у шаблона нет релизов — успешно, «обновления нет».

## Пресеты Renovate

Подключение: `github>a1exv1/go-platform-ci//renovate/<имя>#vX.Y.Z`.

| Пресет | Для кого | Что делает |
|---|---|---|
| `default` | основа остальных | `config:recommended`, `:configMigration`, `minimumReleaseAge: 3 days`; regex-менеджеры для строк `# renovate:` в workflows и Taskfile, для `?ref=` в include Taskfile `ci` и для тега пресета в `renovate.json`; группы `go toolchain`, `golangci-lint`, `go-platform-ci`; мажорные обновления любых зависимостей — только после подтверждения в Dependency Dashboard; `postUpdateOptions: [gomodTidy]` |
| `library` | библиотеки | `default`, но `go.mod` не обновляется (минимальные версии зависимостей); исключение — PR об уязвимостях |
| `service` | сервисы | `default`, плюс все модули `github.com/a1exv1/go-platform-*` обновляются в сервисе одной группой `go-platform modules`, одним PR (ADR 0008 шаблона); набор версий проверяет CI сервиса |
| `template` | шаблон сервисов | `default` без исключений |

Политика Go: патчи — одной группой `go toolchain` (`separateMinorPatch: true`: без него Renovate кладёт патч в минорное обновление, и он выключается вместе с минором); минорные версии Renovate не предлагает (новую версию Go добавляют руками в матрицу N-1 и N); мажорные — только после подтверждения в Dependency Dashboard. Версию Task (`task-version` и `setup-task`) Renovate берёт из релизов `go-task/task` без префикса `v`. Actions закреплены полным SHA с тегом в комментарии, Renovate обновляет SHA и комментарий вместе.

Версия `ci` в вызовах workflow, в `?ref=` Taskfile и в теге пресета поднимается одним PR (группа `go-platform-ci`), иначе `version-check` упадёт на расхождении.

## Выпуск

Выпуск — кнопкой: `release.yml` сначала проверяет, потом создаёт тег и GitHub Release. Тег, попавший в `proxy.golang.org`, заменить нельзя, поэтому все проверки идут до создания тега.

### Порядок

1. В PR в `main` добавить в `CHANGELOG.md` раздел `## [X.Y.Z] - YYYY-MM-DD` (дата выпуска по UTC) и обновить ссылки внизу:

   ```markdown
   [Unreleased]: https://github.com/<owner>/<repo>/compare/vX.Y.Z...HEAD
   [X.Y.Z]: https://github.com/<owner>/<repo>/compare/vA.B.C...vX.Y.Z
   ```

   Для первого выпуска — `[X.Y.Z]: https://github.com/<owner>/<repo>/releases/tag/vX.Y.Z`.

   Текст релиза — раздел до следующего заголовка `## ` или до первой строки-определения ссылки `[x]: …`, что встретится раньше. Такая строка внутри раздела обрежет текст релиза: ссылки в разделе пишите встроенными, `[текст](url)`.
2. Слить PR и дождаться зелёного `ci.yml` на коммите в `main`.
3. Запустить выпуск на ветке `main`:

   ```sh
   gh workflow run release.yml --ref main -f version=vX.Y.Z
   ```

`release.yml` проверяет:
- запуск идёт на `main`, и `main` с тех пор не ушёл вперёд;
- формат `vX.Y.Z`, тега ещё нет, версия больше наибольшего существующего тега;
- в CHANGELOG есть непустой раздел с датой запуска (UTC) и ссылки `[X.Y.Z]` и `[Unreleased]`;
- `proxy.golang.org` отдаёт модуль по SHA проверяемого коммита (`go mod download` с проверкой по `sum.golang.org`): тег модуля, который прокси не примет, потребители скачать не смогут, а заменить тег нельзя. Модуль под `GOPRIVATE`, `GONOPROXY` или `GONOSUMDB` (из окружения или `go env -w`) не проверяется и вовне не запрашивается; приватному репозиторию — вход `proxy-check: false`. Частая причина отказа — в корневом модуле нет Go-кода (ADR 0003);
- последний запуск `ci.yml` по push в `main` на этом коммите завершён успешно.

Ссылки в CHANGELOG принимаются в формах GitHub (`/compare/`, `/releases/tag/`) и GitLab (`/-/compare/`, `/-/releases/`, `/-/tags/`).

Затем задача `publish` в окружении `release` повторяет проверку тегов и CHANGELOG и вызывает `gh release create vX.Y.Z --target <SHA>` с текстом раздела CHANGELOG. После этого она через API проверяет, что тег `vX.Y.Z` указывает на проверенный коммит; если тег успели создать раньше на другом коммите, Release оказался на чужом теге — шаг падает, нужны ручные действия. Если задан `dispatch-workflow`, она затем запускает этот workflow на теге (`gh workflow run <файл> --ref vX.Y.Z`); у сервиса так публикуется образ `vX.Y.Z`. Если запуск не удался, выпуск уже сделан: шаг падает с командой для ручного запуска.

Если дата в разделе не совпала с датой запуска (выпуск перенесли на другой день), дату правят PR в `main` и запускают выпуск заново.

### Настройки репозитория потребителя

Вне кода, один раз на репозиторий:

| Настройка | Где | Значение |
|---|---|---|
| Окружение `release` | Settings → Environments | Deployment branches and tags: только ветка `main` |
| Неизменяемые релизы | Settings → General → Releases | Enable release immutability |
| Ruleset для тегов | Settings → Rules → Rulesets, tag ruleset, цель `v*` | Restrict updates, Restrict deletions, Block force pushes; без обхода |
| Ruleset для `main` | Settings → Rules → Rulesets, branch ruleset, цель — ветка по умолчанию | Require a pull request; Require status checks (см. ниже); Restrict deletions; Block force pushes |

**Теги создаются только workflow `release`.** Ruleset не запрещает создавать теги `v*`: в репозитории личного аккаунта GitHub не даёт добавить GitHub Actions в список обхода, а запрет без обхода заблокировал бы и сам выпуск (ADR 0002). Тег, созданный руками, не проходит проверок — так не делать.

Обязательные проверки для `main`. Имена задач вложенного вызова зависят от версий Go (`ci / test (go 1.27.5)`) и меняются при обновлении. Удобнее одна итоговая задача в `ci.yml` потребителя, как `ci-ok` в этом репозитории:

```yaml
  ci-ok:
    if: always()
    needs: [ci]
    runs-on: ubuntu-24.04
    permissions: {}
    steps:
      - env:
          RESULT: ${{ needs.ci.result }}
        run: test "$RESULT" = success || test "$RESULT" = skipped
```

### Выпуск самого `ci`

Тем же `release.yml` через `release-ci.yml` (вызов `./.github/workflows/release.yml` из того же коммита):

```sh
gh workflow run release-ci.yml --ref main -f version=vX.Y.Z
```

`release-ci.yml` передаёт `dispatch-workflow: ci.yml`: после выпуска `ci.yml` запускается на теге и проверяет путь публикации образа по тегу — фикстура сервиса публикуется как `ghcr.io/a1exv1/go-platform-ci/fixture-service:vX.Y.Z`.

## Разработка

Нужны Go 1.26+ (в CI — 1.27.5), Node.js 24.10+ (`npx renovate`), [uv](https://docs.astral.sh/uv/) (для `uvx zizmor`), `task`, `git`, `curl` и Docker (см. [Локальный Docker](#локальный-docker)).

Корень репозитория — Go-модуль CLI. Корневой `Taskfile.yml` подключает `taskfiles/go.yml` локальным путём, поэтому общие задачи (`lint`, `test`, `test-integration`, `tidy-check`, `vuln`) работают на самом `ci`, а `platform-ci` собирается из рабочей копии.

```sh
task check           # всё: lint, lint-ci, tidy-check, test, test-integration, test-renovate, test-workflows
task test            # юнит-тесты CLI
task test-integration  # интеграционные тесты (internal/fixtures, тег integration): taskfiles на фикстурах
task test-fixtures   # то же, только тесты фикстур
task test-renovate   # тег renovate: сухой прогон извлечения и статические проверки пресетов
task lint-ci         # renovate-config-validator, actionlint, zizmor
task test-workflows  # scripts/test/workflows_test.sh
```

- `task lint-ci` в CI и локально — одна и та же команда. zizmor выполняет онлайн-аудиты, только если задан `GH_TOKEN` (в CI задан всегда); локально: `GH_TOKEN=$(gh auth token) task lint-ci`.
- Фикстуры подключают `taskfiles/` локальным путём (`../../taskfiles/go.yml`), поэтому CI на ветке проверяет Taskfile и CLI этого же коммита, а не опубликованный тег. `ci.yml` вызывает workflows как `./.github/workflows/…` — тоже из этого коммита, в том числе `go-library.yml` для корневого модуля. `version-check` допускает локальный include только в самом `go-platform-ci`.
- Отрицательные проверки (`internal/fixtures`): сломанная копия фикстуры во временном git-репозитории должна дать падение — лишний `require` (`tidy-check`), испорченный и новый сгенерированный файл (`generate-check`), запрещённый импорт (`lint`, `arch-lint`), `null` в модуле платформы (`lint-config`), proto без пакета и удалённое поле (`proto-lint`, `proto-breaking`). Сверку версий `version-check` проверяют юнит-тесты `internal/versioncheck`.
- `scripts/test/workflows_test.sh` проверяет workflows: ключи `with:` есть среди входов вызываемого workflow, reusable workflows не вызывают соседей через `./` (только `$/`), в `concurrency` нет `github.job`, все задачи `ci.yml` перечислены в `needs` у `ci-ok`.
- Новая задача в `ci.yml` добавляется в `needs` задачи `ci-ok` — это единственная обязательная проверка `main`.

## Лицензия

[MIT](LICENSE).
