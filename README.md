# go-platform-ci

Общие CI-материалы для репозиториев платформы `go-platform-*`: CLI `platform-ci`, Taskfile-модули, эталонная конфигурация golangci-lint, пресеты Renovate, переиспользуемые workflows GitHub Actions и компоненты GitLab CI/CD. Один репозиторий задаёт то, что должно одинаково обновляться в библиотеках и сервисах.

Логика платформы (сборка конфига линтера, сверка версий, отчёты тестов, сборка образа, проверки и выпуск) живёт в CLI `platform-ci` и Taskfile, а не в синтаксисе конкретного CI: workflows GitHub и компоненты GitLab только организуют задачи и забирают результаты из каталога [`.ci-out/`](#контракт-ci-out). Любую задачу CI можно повторить локально одной командой `task …`. Сами репозитории платформы хостятся на GitHub, а проекты на GitLab подключают компоненты из публичного зеркала `gitlab.com/a1exv1/go-platform-ci` ([подключение](#подключение-на-gitlab)).

Потребители закрепляют полную версию `vX.Y.Z` во всех трёх местах: вызов workflow (`@v0.8.1`) или, на GitLab, ссылка компонента (`component: …@v0.8.1`), include Taskfile (`?ref=v0.8.1`) и пресет Renovate (`#v0.8.1`). Плавающих тегов нет. Ломающие изменения выходят только в новой мажорной версии (до `v1` — в минорной) и записываются в [CHANGELOG](CHANGELOG.md).

Входы и выходы workflow, имена задач Taskfile, имена пресетов и файлы `.ci-out/` с их ключами — публичный контракт. Публичный контракт также — подкоманды `platform-ci`, имена правил depguard эталона (`hygiene`, `golden-*`) и переменные Taskfile. Решения и замеры v0.1 — в [ADR 0002](docs/adr/0002-implementation-v0.1.md), доставка CLI и решения v0.2 — в [ADR 0003](docs/adr/0003-cli-delivery.md), контракт `.ci-out/`, операции хостинга и тонкий адаптер (v0.3) — в [ADR 0004](docs/adr/0004-ci-out-contract.md), адаптер GitLab, зеркало и самопроверка (v0.4) — в [ADR 0005](docs/adr/0005-gitlab-adapter.md), готовые бинарники инструментов и `platform-ci` из выпуска (v0.5) — в [ADR 0006](docs/adr/0006-platform-ci-release-binaries.md), находки потребителей v0.6 — в [ADR 0007](docs/adr/0007-v0.6-consumer-findings.md), сервис без proto, общая `generate` и файлы платформы и автора (v0.7) — в [ADR 0008](docs/adr/0008-v0.7-service-without-proto.md), проверенный стек — в [ADR 0001](docs/adr/0001-verified-stack.md).

| Каталог | Что внутри |
|---|---|
| `.github/workflows/` | `go-library.yml`, `go-service.yml`, `release.yml`, `platform-upgrade.yml` — для потребителей; `ci.yml`, `release-ci.yml`, `mirror.yml` — для самого репозитория |
| `templates/` | компоненты GitLab CI/CD `go-library`, `go-service`, `release`, `platform-upgrade` — пара к workflows GitHub |
| `.gitlab-ci.yml` | пайплайн зеркала на gitlab.com: самопроверка компонентов на фикстурах и релиз каталога по тегу (выполняется только в зеркале) |
| `taskfiles/` | `go.yml` — общие задачи Go; `service.yml` — задачи сервиса |
| `cmd/platform-ci/`, `internal/` | CLI `platform-ci` (Go-модуль в корне репозитория) |
| `toolset/` | манифест инструментов (`manifest.yaml`) и установщик бинарников, встроенные в CLI (`embed.go`): скачивание с проверкой sha256, подкоманда `platform-ci tool` |
| `golangci/` | эталон golangci-lint в двух слоях (`hygiene.yml`, `golden-path.yml`), встроенный в CLI (`embed.go`) |
| `renovate/` | пресеты `default`, `library`, `service`, `template` |
| `internal/fixtures/` | интеграционные тесты taskfiles на фикстурах и пресетов Renovate |
| `internal/workflows/` | тест тонкости адаптера, статический контрактный тест двух адаптеров, проверки workflows и компонентов |
| `internal/contract/`, `internal/mirror/`, `internal/cmd/mirror/` | сверка `.ci-out/` с эталоном `tests/ci-out.golden`; отправка в зеркало и сверка тега |
| `.platform-tools.yaml` | дополнение манифеста инструментов самого `ci` (actionlint) |
| `tests/` | фикстуры: библиотека `go-library`, сервис `go-service` и сервис без proto `go-service-noproto` (файлы платформы и автора, как у генератора шаблона) |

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
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.8.1
    permissions:
      contents: read
      security-events: write # SARIF golangci-lint в code scanning
```

Файл называется `ci.yml` и запускается по `push` в `main`: `release.yml` проверяет именно его запуски на коммите (имя меняется входом `ci-workflow`).

Расписание — **ежедневно** (`17 4 * * *`), и в библиотеке, и в сервисе. По расписанию идёт только `vuln` (меньше минуты), а новая запись в базе уязвимостей Go касается уже выпущенного кода. При еженедельном запуске проект узнаёт о ней с опозданием до недели. Минута на 4:17 UTC, а не на 0:00, чтобы не попасть в пиковую очередь раннеров.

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
    uses: a1exv1/go-platform-ci/.github/workflows/release.yml@v0.8.1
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
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.8.1
    flatten: true # задачи доступны как task lint, task test

tasks: {} # свои задачи репозитория, если нужны
```

`?ref=` — только тег. SHA не подходит: Task клонирует ref с `depth=1`, и коммит по SHA не находится (проверено, ADR 0002). Include обязан быть git-адресом с `?ref=`: из него задача `ci-install` берёт версию CLI `platform-ci` и ставит её в `.bin/` (бинарник из выпуска `ci` того же тега, см. [Инструменты и `platform-ci`](#инструменты-и-platform-ci)). Версия в `?ref=` должна совпадать с версией вызова workflow — это проверяет задача `version-check`.

Go для установки CLI не нужен: `platform-ci` скачивается готовым бинарником. Go нужен задачам, которые собирают и тестируют ваш код, и ссылке не на тег (там `go install`, Go 1.26 или новее).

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

Остальное в эталоне (набор линтеров, исключения, форматтеры) — гигиена без выключателя. Сюда входят:

- `run.build-tags: [integration]`: файлы `*_integration_test.go` (`//go:build integration`) линтуются так же, как остальные. Строка `build-tags` в `.golangci.local.yml` для этого больше не нужна.
- forbidigo профиля золотого пути запрещает `http.DefaultServeMux`, `http.Handle`, `http.HandleFunc`, `http.ListenAndServe` и `http.ListenAndServeTLS`. `net/http/pprof` в `init` регистрирует pprof на `DefaultServeMux`, и сервер на нём публикует pprof наружу. forbidigo сверяет идентификаторы, а не аргументы, поэтому функции запрещены целиком, даже с обработчиком не `nil`. Методы своих `*http.ServeMux` и `*http.Server` (`mux.HandleFunc`, `srv.ListenAndServe`) и `httptest` не задеты. `null` это правило не отключает; осознанное использование — `//nolint:forbidigo // <причина>`.
- contextcheck видит только вызывающих внутри репозитория. Конструктор без `context.Context` (`New`), который передаёт `context.Background()` в стороннюю библиотеку, получает замечание. Исключения в эталоне нет: исключение по имени функции скрыло бы настоящие пропуски контекста у всех потребителей. Пишите явно, с причиной (nolintlint её требует): `//nolint:contextcheck // конструктор без контекста: пул создаётся до запуска, отмена — Close`.

Проект вне платформы отключает правило depguard значением `null`:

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
  "extends": ["github>a1exv1/go-platform-ci//renovate/library#v0.8.1"]
}
```

Пресеты лежат в каталоге `renovate/`, поэтому путь — `//renovate/<имя>`, а тег — после `#`. Нужно приложение [Mend Renovate](https://github.com/apps/renovate) на репозитории.

Проекты на GitLab: ссылку на компонент (`component: gitlab.com/a1exv1/go-platform-ci/<имя>@vX.Y.Z`) обновляет встроенный менеджер `gitlabci` (источник `gitlab-tags`; файлы — `.gitlab-ci.yml` и `.gitlab/**/*.yml`). Версия компонента, `?ref=` в Taskfile и тег пресета входят в одну группу `go-platform-ci` и обновляются одним запросом. В компонентах и `.gitlab-ci.yml` Renovate также ведёт версии Go, образ `docker` и пару `PLATFORM_CI_TASK_VERSION` + `PLATFORM_CI_TASK_SHA256` (версия и хеш Task меняются вместе).

### `.gitignore`

Эталон один для всех репозиториев платформы и проектов на ней:

```gitignore
# ОС и редакторы
.DS_Store
Thumbs.db
.idea/
.vscode/
*.swp
*~

# Go
/*.test
/*.out
/*.prof
/vendor/
go.work
go.work.sum

# Общий CI платформы
.bin/
.task/
.ci-out/
.go/
.golangci.yml
.go-arch-lint.yml

# Локальное окружение и секреты
.env
.env.*
!.env.example
.envrc

# Агенты и личное
.scratch/
.superpowers/
CLAUDE.local.md
.claude/settings.local.json

# Локальное для репозитория
```

Блок копируется без изменений; своё добавляется только в последний раздел «Локальное для репозитория» (у `ci` там `dist/`). Строки `/*.test`, `/*.out`, `/*.prof` привязаны к корню намеренно: файлы с такими расширениями в подкаталогах (например, тестовые данные `coverage.out`) могут отслеживаться.

Каталоги общего CI: `.bin/` — `platform-ci`, golangci-lint и каталог инструментов `.bin/tools`, `.golangci.yml` — результат `lint-config`, `.go-arch-lint.yml` — результат `arch-config` у сервиса из генератора (отслеживаемый `.go-arch-lint.yml` сервиса без генератора эта строка не скрывает, см. [два источника настроек](#два-источника-настроек-платформа-и-автор)), `.ci-out/` — отчёты и значения задач ([контракт](#контракт-ci-out)), `.task/` — кеш удалённых Taskfile, `.go/` — кеш модулей и сборки Go в компонентах GitLab (`GOMODCACHE`, `GOCACHE` в каталоге проекта; задачи его не видят). Строки `coverage.out`, `report.xml` и `golangci.sarif` прежних версий больше не нужны.

Ещё нужен `LICENSE` (MIT). `tools/go.mod` не нужен: версии инструментов задаёт манифест `ci` (при необходимости — `.platform-tools.yaml`, см. [Инструменты и `platform-ci`](#инструменты-и-platform-ci)).

## Модуль `examples/` в репозитории библиотеки

Пример использования, которому нужны тяжёлые зависимости (connect, gRPC, драйвер очереди), выносится в отдельный модуль `examples/`: они не попадают в `go.mod` библиотеки. Модуль ссылается на библиотеку через `replace`:

```text
examples/go.mod        module <модуль библиотеки>/examples; replace <модуль библиотеки> => ../
examples/Taskfile.yml  тот же include taskfiles/go.yml, что в корне, с тем же ?ref=
```

`examples/Taskfile.yml` повторяет корневой: `go.yml` по `?ref=` той же версии и, если нужно, свои задачи (например, `generate`). CI вызывает `go-library` второй раз — в каталоге `examples`:

```yaml
jobs:
  library:
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.8.1
    permissions:
      contents: read
      security-events: write

  examples:
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.8.1
    with:
      working-directory: examples
      artifact-prefix: examples- # имена артефактов двух вызовов не должны совпасть
    permissions:
      contents: read
      security-events: write

  ci-ok:
    if: always()
    needs: [library, examples]
    runs-on: ubuntu-slim
    permissions: {}
    steps:
      - env:
          LIBRARY: ${{ needs.library.result }}
          EXAMPLES: ${{ needs.examples.result }}
        run: |
          for r in "$LIBRARY" "$EXAMPLES"; do
            test "$r" = success || test "$r" = skipped || exit 1
          done
```

- `ci-ok` — единственная обязательная проверка ветки `main`. Она падает, если упал или отменён любой из двух вызовов. `skipped` допустим: по расписанию выполняется только `vuln`.
- Модуль `examples/` проходит весь набор: `lint`, `test`, `test-integration`, `vuln`, `tidy-check`, `generate-check`, `version-check`. Тест полного цикла примера — условие выпуска: `release-check` ждёт все запуски `ci.yml` на коммите, и задача `examples` входит в тот же запуск.
- Renovate (пресет `library`) читает `examples/go.mod` и `examples/Taskfile.yml`. Уязвимость поднимается в обоих `go.mod` одной веткой, `?ref=` обоих Taskfile — в PR группы `go-platform-ci`. Обычные обновления не открываются ни в корне, ни в `examples/`.
- После ручной правки зависимостей корня запустите `task tidy` и в `examples/`. Иначе задача `examples` упадёт на `tidy-check` с подсказкой: «выполните `go mod tidy` в examples и закоммитьте go.mod и go.sum».
- Кодогенерацию примера запускайте из `go:generate` (`//go:generate buf generate`): тогда `generate-check` проверяет свежесть сгенерированного кода, а `buf` берётся из манифеста ([Задачи Taskfile](#задачи-taskfile), `generate-check`).
- На GitLab — то же: второе подключение компонента `go-library` со входами `working-directory: examples` и `artifact-prefix: examples-` (префикс входит и в имена задач).

## Подключение сервиса

Всё как у библиотеки, но с `go-service.yml`, `taskfiles/service.yml` и пресетом `service`. Кроме файлов библиотеки, сервису обязательны:

- главный пакет в `./cmd/<имя>/` (или вход `main-package`);
- архитектурные правила: `.go-arch-lint.yml` или, у сервиса из генератора шаблона, `.go-arch-lint.platform.yml` (+ необязательный `.go-arch-lint.local.yml`, [два источника настроек](#два-источника-настроек-платформа-и-автор));
- `.platform.yaml` — для `platform-upgrade`, если workflow подключён.

`buf.yaml` и `.proto` — только у сервиса с proto. Сервис без proto (нет ни одного `.proto` и нет `buf.yaml`) проходит задачу `proto`: `proto-lint` и `proto-breaking` пропускаются со строкой. `buf.yaml` без единого `.proto` — ошибка конфигурации: удалите `buf.yaml` или добавьте `.proto`. Пример — фикстура `tests/go-service-noproto`.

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
    uses: a1exv1/go-platform-ci/.github/workflows/go-service.yml@v0.8.1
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
    uses: a1exv1/go-platform-ci/.github/workflows/release.yml@v0.8.1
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
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.8.1
    flatten: true
  service:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.8.1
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
    uses: a1exv1/go-platform-ci/.github/workflows/platform-upgrade.yml@v0.8.1
    permissions:
      contents: read
```

Пока это заглушка: читает `template:` из `.platform.yaml`, сравнивает с наибольшим тегом `vX.Y.Z` шаблона (`git ls-remote` по входу `template-url`) и пишет в сводку задачи, если доступна новая версия. PR не открывает. Теги шаблона ставит только его выпуск: тег `vX.Y.Z`, поставленный вручную, — нарушение процесса, и `platform-upgrade` его не отличит.

### Остальное

- `.golangci.local.yml`, `.gitignore`, `LICENSE` — как у библиотеки.
- Сервис с testcontainers: `vuln` находит [GO-2026-6865](https://pkg.go.dev/vuln/GO-2026-6865) (паника на кадрах из двух блоков) в `github.com/klauspost/compress` до v1.20.2. Зависимость косвенная, через `github.com/moby/go-archive`. Пока testcontainers её не поднимет, закрепите исправленную версию в сервисе, например последнюю в линии 1.20: `go get github.com/klauspost/compress@v1.20.5 && go mod tidy`. Строка в `go.mod` остаётся `// indirect`. Когда testcontainers сам потребует v1.20.2 или новее, закрепление станет не нужно.
- `renovate.json`:

  ```json
  {
    "$schema": "https://docs.renovatebot.com/renovate-schema.json",
    "extends": ["github>a1exv1/go-platform-ci//renovate/service#v0.8.1"]
  }
  ```

- `.platform.yaml` — верхнеуровневая строка `template: vX.Y.Z` (версия шаблона, из которого создан сервис).
- Пакет версии сборки: по умолчанию ldflags пишут версию и коммит в переменные `version` и `commit` пакета `github.com/a1exv1/go-platform-core/buildinfo`. Другой пакет задаётся входом `buildinfo-package`.

## Два источника настроек: платформа и автор

Генератор шаблона собирает часть файлов сервиса из частей возможностей. Такие файлы — **файлы платформы**: при обновлении каркаса их перезаписывают. Свои правила автор сервиса держит в **файле автора** поверх них. Оба файла необязательны и коммитятся.

| Что | Файл платформы | Файл автора | Результат |
|---|---|---|---|
| golangci-lint (`lint-config`) | `.golangci.platform.yml` | `.golangci.local.yml` | `.golangci.yml` (не коммитится) |
| инструменты (`tool`) | `.platform-tools.platform.yaml` | `.platform-tools.yaml` | итоговый манифест в памяти (`tool list`) |
| go-arch-lint (`arch-config`) | `.go-arch-lint.platform.yml` | `.go-arch-lint.local.yml` | `.go-arch-lint.yml` (не коммитится) |

Порядок слоёв — эталон (или встроенный манифест) → платформа → автор. Слияние YAML у `lint-config` и `arch-config` одно (`internal/yamlmerge`):

- словарь со словарём сливается вглубь;
- список со списком: элементы следующего слоя дописываются в конец, повторы не убираются;
- скаляр (и смена типа) перекрывается значением следующего слоя.

Конфликты имён дают ошибку (код 2) с именем и обоими файлами:

- `lint-config`: правила depguard файла платформы — только `platform-*`; правила эталона он только отключает через `null` (по тем же правилам, что файл автора). У автора префикс `platform-` занят, его правила — `local-*`. Одно имя в двух файлах — ошибка.
- `arch-config`: имена в `components` и `vendors` файла автора не совпадают с именами платформы. `deps` компонента платформы автор дописывает (списки `mayDependOn`, `canUse` растут). `version` задаёт только файл платформы.
- `tool`: запись автора с тем же `name` перекрывает запись платформы целиком; повтор `name` внутри одного файла — ошибка.

`arch-config` без `.go-arch-lint.platform.yml` ничего не делает: сервис без генератора держит свой `.go-arch-lint.yml`, как раньше. `.go-arch-lint.yml`, собранный `arch-config`, начинается со строки `# Сгенерировано platform-ci arch-config`. Свой файл без этой строки при наличии файла платформы `arch-config` не перезаписывает, а падает с подсказкой. `.go-arch-lint.local.yml` без файла платформы — тоже ошибка, как и собранный `.go-arch-lint.yml` без файла платформы (устаревшие правила). `null` и пустые значения в файлах `arch-config` запрещены: при слиянии они стёрли бы раздел платформы.

Строка `.go-arch-lint.yml` в эталоне [`.gitignore`](#gitignore) нужна сервису из генератора: собранный файл не коммитится. Сервису без генератора она не мешает: `.gitignore` не скрывает отслеживаемые файлы, правки `.go-arch-lint.yml` видны в `git status` и коммитятся как обычно. Новый `.go-arch-lint.yml` в таком сервисе добавляется один раз через `git add -f .go-arch-lint.yml`.

## Приватный репозиторий

Приватная библиотека или сервис, зависящие только от публичных модулей платформы, проходят CI без настроек. Что меняется по сравнению с публичным репозиторием:

| Что | Публичный | Непубличный (private, internal) | Почему |
|---|---|---|---|
| Замечания `lint` | SARIF в code scanning | шаг «SARIF не загружен — непубличный репозиторий» (строка в логе и сводке), замечания — аннотациями к строкам кода (первые 10, как и в публичном) и полным списком в сводке задачи `lint` и в логе | code scanning в непубличном репозитории есть только с платной GitHub Code Security, а действию загрузки нужно ещё право `actions: read`, которое задача `lint` не просит (вложенная задача не может просить больше, чем выдал вызывающий, — новое право сломало бы всех потребителей) |
| `proxy-check` выпуска | модуль по SHA должен быть в `proxy.golang.org` | пропуск со строкой в логе | прокси не видит непубличные модули; запрос отправил бы путь модуля на публичные серверы |
| Образ в `ghcr.io` | как есть | как есть | `GITHUB_TOKEN` с `packages: write` публикует пакет, привязанный к репозиторию; первый опубликованный пакет приватный. На плане Free приватным пакетам дано 500 МБ хранения (общие с артефактами Actions); скачивание из Actions бесплатно |
| `platform-upgrade` | как есть | как есть | шаблон публичный; приватный шаблон на том же хостинге читается токеном задачи |

Видимость определяет задача `repo-visibility`: из события GitHub (`repository.visibility`), а где его нет (например, `schedule`) — запросом `GET /repos/{owner}/{repo}` токеном задачи. Не удалось — `unknown`, и `lint` ведёт себя как в непубличном репозитории, а не падает; `release-check` в этом случае отказывает. Приватный репозиторий с GitHub Code Security получит SARIF в следующей мажорной версии `ci` (задаче `lint` нужно право `actions: read`).

**Свои приватные модули.** Если код зависит от своих приватных репозиториев (общие схемы событий, внутренние библиотеки):

1. Создайте fine-grained PAT: владелец — владелец модулей, доступ только к их репозиториям, право Repository permissions → Contents: Read-only. `GITHUB_TOKEN` для этого не годится: он читает только свой репозиторий.
2. Положите его секретом репозитория (например, `GO_PRIVATE_TOKEN`) и передайте в вызов:

   ```yaml
   jobs:
     ci:
       uses: a1exv1/go-platform-ci/.github/workflows/go-service.yml@vX.Y.Z
       with:
         go-private: github.com/acme/*
       secrets:
         go-private-token: ${{ secrets.GO_PRIVATE_TOKEN }}
   ```

   То же — в вызове `release.yml`, если выпуск собирает вложения. На GitLab — вход `go-private` компонентов; токен — маскированная переменная `PLATFORM_CI_GO_PRIVATE_TOKEN` (PAT с `read_repository`), без неё — `CI_JOB_TOKEN` (в проектах модулей разрешите доступ этому проекту: Settings → CI/CD → Job token permissions).

`GOPRIVATE` действует во всех задачах, где качаются модули (`version-check`, `lint`, `tidy`, `generate`, тесты, `integration`, `vuln`, образ, выпуск): go берёт эти модули из git, минуя `proxy.golang.org` и `sum.golang.org`. Токен лежит только в переменной окружения `PLATFORM_CI_GO_PRIVATE_TOKEN`; git получает его от помощника учётных данных, привязанного к серверу хостинга (`credential.<сервер>.helper` через `GIT_CONFIG_*`): токена нет в argv, URL, логах и `.gitconfig`, другим хостам он не отдаётся (тест `internal/workflows` с настоящим git). Образ собирает ko на раннере, без Dockerfile: токен не попадает ни в слои, ни в историю образа. В `release.yml` токен получает только шаг `assets-task`, а не задача `publish` целиком (в ней же токен с правом записи). Переменные `GIT_CONFIG_COUNT`, `GIT_CONFIG_KEY_0` и `GIT_CONFIG_VALUE_0` заняты платформой: свои пары `GIT_CONFIG_*` в задачах CI не задавайте, `platform-ci` дописывает свои после имеющихся.

Renovate для приватных модулей настраивается отдельно: в `renovate.json` — `hostRules` с `matchHost: "github.com"` и токеном только на чтение (зашифрованным, `encrypted`), а у приложения Renovate — доступ к репозиториям модулей.

## Подключение на GitLab

Проекты на GitLab подключают компоненты CI/CD из публичного зеркала `gitlab.com/a1exv1/go-platform-ci` (каталог CI/CD gitlab.com). Входы, задачи и файлы `.ci-out/` — те же, что у workflows GitHub; отличия — в таблице раздела [«Перенос проекта между GitHub и GitLab»](#перенос-проекта-между-github-и-gitlab). `include: remote` с GitHub не поддерживается: в таком файле нет контекста компонента, а Renovate не понимает такую ссылку.

### `.gitlab-ci.yml`

Библиотека:

```yaml
# Обязательно: без workflow:rules при открытом MR каждый push создаёт два пайплайна — ветки и MR
# (компоненты своего workflow не задают). Последнее правило оставляет теги, а на ветке без открытого MR — push, расписание и ручной запуск.
workflow:
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
    - if: $CI_COMMIT_BRANCH && $CI_OPEN_MERGE_REQUESTS
      when: never
    - when: always

include:
  - component: gitlab.com/a1exv1/go-platform-ci/go-library@v0.8.1
```

Сервис — вместо `go-library` (проверки библиотеки он уже включает):

```yaml
include:
  - component: gitlab.com/a1exv1/go-platform-ci/go-service@v0.8.1
    inputs:
      main-package: ./cmd/app
```

Выпуск по кнопке и сверка версии шаблона — отдельные компоненты, подключаются рядом:

```yaml
include:
  - component: gitlab.com/a1exv1/go-platform-ci/release@v0.8.1
  - component: gitlab.com/a1exv1/go-platform-ci/platform-upgrade@v0.8.1
```

Правила подключения:

- **Все компоненты одного подключения — одной версии.** Скрытая задача `.platform-ci-go` (образ Go, установка Task) копируется в каждый компонент; при разных версиях действует последнее определение.
- Входы такие же, как у workflows (`go-versions` — массив, а не строка JSON), плюс `stage` (стадия проверок, по умолчанию `test`) и у сервиса `stage-publish` (по умолчанию `deploy`). Стадии стандартные, `stages:` объявлять не нужно; выпуск стоит в `.post`.
- `artifact-prefix` на GitLab — префикс имён задач (`library-lint`): так два подключения в одном пайплайне не смешиваются. Потребителю он не нужен.
- Задача сборки образа без публикации называется `ko-image`, а не `image`: `image` — зарезервированное слово GitLab CI.
- Блок `workflow:rules` из примера обязателен (в примерах сервиса и выпуска он подразумевается): компоненты своего `workflow` не задают, а их задачи заканчиваются правилом `when: on_success`, поэтому без него при открытом MR push запускает пайплайн ветки и пайплайн MR одновременно (документация GitLab, «Avoid duplicate pipelines»). Свой `workflow:rules` в проекте — оставьте правило с `$CI_OPEN_MERGE_REQUESTS`.
- Переопределяете `rules` задачи компонента — добавьте правило ветки по умолчанию перед завершающим, иначе кеш задачи не запишется (политика `pull` по умолчанию):

  ```yaml
  lint:
    rules:
      - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
        variables:
          PLATFORM_CI_CACHE_POLICY: pull-push
      - when: on_success
  ```
- `go-service` включает `go-library` вложенным `include: component` с адресом `$CI_SERVER_FQDN/a1exv1/go-platform-ci` — с того же сервера, где идёт пайплайн. **Свой экземпляр GitLab — зеркалируйте проект по тому же пути `a1exv1/go-platform-ci`** (группа `a1exv1`, проект `go-platform-ci`) и подключайте компоненты из своего зеркала; при другом пути вложенное подключение не найдётся.

Правило публикации образа (`image-publish`; `ko-image` — его отрицание): образ публикуется, если вход `publish` равен `true`, пайплайн запущен событием `push`, `web` или `api` (не MR и не расписанием), а ref — ветка `main` или тег `v*`. В остальных случаях образ только собирается. Публикация стоит в стадии `deploy` и ждёт все проверки; вход в реестр проекта делает `platform-ci registry-login` (`CI_REGISTRY`, `CI_REGISTRY_USER`, `CI_REGISTRY_PASSWORD`, пароль — через stdin). Образ — только `linux/amd64`. Деплою образ отдают переменные dotenv `PLATFORM_CI_IMAGE` и `PLATFORM_CI_BUILD_VERSION` (`needs` с `artifacts: true`).

### Раннеры и доступ

- Раннер `linux/amd64`. Task ставится из архива релиза с проверкой sha256 для `linux_amd64`; на другой архитектуре задача падает на проверке хеша (строка `uname -m` в журнале называет архитектуру).
- **Privileged-раннер** нужен двум задачам: `ko-image` (сборка без публикации грузит образ в Docker) и `integration` (testcontainers). Обе подключают сервис `docker:dind` (образ закреплён, TLS выключен) и требуют раннер с доступом к сервису по сети. Остальным задачам, в том числе публикации образа, Docker не нужен.
- Исходящий доступ: `github.com` и CDN вложений выпусков (удалённый Taskfile по `?ref=`, архив Task, бинарники `platform-ci` и инструментов), `proxy.golang.org`, `sum.golang.org` (модули проекта и `govulncheck` через `go run`).
- Кеш модулей и сборки — `.go/` в каталоге проекта, у каждой задачи свой: ключ — только имя задачи (`$CI_JOB_NAME_SLUG`; у матрицы `test` в нём версия Go, например `library-test---1-27-5`), общего кеша между задачами нет. Пишет кеш (`pull-push`) только пайплайн ветки по умолчанию, в MR, других ветках и тегах задачи его только читают (`pull`). Задача с токеном на запись (выпуск, публикация, открытие PR/MR) кеш не читает и не пишет; `upgrade` — тоже без кеша. Каталог добавляется в `.gitignore` вместе с `.ci-out/` (см. [`.gitignore`](#gitignore)).
- Ключ без `go.sum` — осознанно: у GitLab нет запасных ключей по префиксу (на GitHub ключ с `go.sum` и `restore-keys`), и MR, меняющий `go.sum` (Renovate), всегда начинался бы с холодного кеша.
- Кеш накапливает старые версии модулей; сброс — кнопка **Clear runner caches** (Build → Pipelines).
- Оставьте включённой настройку проекта **Use separate caches for protected branches** (Settings → CI/CD → General pipelines, включена по умолчанию): кеш защищённых веток (`main`) отделён от кеша незащищённых, и пайплайн незащищённой ветки не подложит свой кеш в `main`.
- Защитите `main` и теги `v*` (Allowed to create — Maintainers): задача `release` создаёт тег токеном задачи с правами запустившего её пользователя.
- Не заводите переменную CI `GITLAB_TOKEN` в проекте (и в группе): `platform-ci` берёт токен GitLab в порядке `GITLAB_TOKEN`, затем `CI_JOB_TOKEN`, поэтому с такой переменной задача `release` создаёт тег и релиз от имени владельца этого токена, а не запустившего её пользователя. Токену своего `renovate-runner` дайте другое имя.
- Упавшая проверка с `allow_failure: true` выпуск не блокирует: `release` стоит в `.post` без `needs` и пропускается только при упавшей или отменённой обязательной проверке.

### Остальные файлы

- `Taskfile.yml`, `.golangci.local.yml`, `LICENSE` — как у проекта на GitHub; версия в `?ref=` совпадает с версией компонента (`version-check` сверяет ссылку компонента — тег, SHA или ветку — с `?ref=`).
- `renovate.json` — тот же пресет `github>a1exv1/go-platform-ci//renovate/<имя>#vX.Y.Z`. Ссылки на компоненты, `?ref=` и тег пресета обновляются одним запросом (раздел [«Пресеты Renovate»](#пресеты-renovate)).
- Renovate на GitLab Free: приложение Mend для GitLab.com требует платного GitLab, поэтому нужен свой [`renovate-runner`](https://gitlab.com/renovate-bot/renovate-runner) по расписанию пайплайна. Токен — scope `api`, роль Developer, в переменной CI с собственным именем (например `RENOVATE_TOKEN`), а не `GITLAB_TOKEN`; `RENOVATE_GITHUB_COM_TOKEN` — токен github.com только на чтение (для пресета с GitHub).
- Выпуск: раздел `## [X.Y.Z] - <дата UTC>` и ссылки внизу CHANGELOG попадают в `main` через MR, пайплайн `main` зелёный, затем запуск ручной задачи `release` с `VERSION=vX.Y.Z`. Ссылки CHANGELOG принимаются в формах GitLab (`/-/compare/`, `/-/releases/`, `/-/tags/`).

## Перенос проекта между GitHub и GitLab

Проект переносится между хостингами без переписывания логики: оба адаптера (workflows GitHub и компоненты GitLab) запускают одни и те же задачи Taskfile и принимают одни и те же входы.

Что менять при переносе:

1. Заменить файл подключения: `.github/workflows/*.yml` с вызовами `uses: …@vX.Y.Z` — на `.gitlab-ci.yml` с `include: component: …@vX.Y.Z` (и обратно). Версия остаётся той же.
2. `Taskfile.yml`, `.golangci.local.yml`, `renovate.json` и `.gitignore` не меняются (в `.gitignore` должны быть `.ci-out/` и `.go/`).
3. Настроить новый хостинг: защита `main` и тегов `v*`, раннеры, Renovate — разделы [«Подключение на GitLab»](#подключение-на-gitlab) и [«Настройки репозитория потребителя»](#настройки-репозитория-потребителя).
4. Версия Task: вход `task-version` есть только у workflows GitHub; на GitLab версию и хеш архива задаёт сам компонент.

Отличия адаптеров — только в таблице ниже; её сверяет с перечнем расхождений тест `internal/workflows`. Он же следит, чтобы множества задач Taskfile и входов в паре совпадали.

| Пара | Что | Сторона | Причина |
|---|---|---|---|
| `go-library` | `has-integration` | github | GitLab проверяет наличие интеграционных тестов правилом rules:exists, задача не нужна |
| `go-library` | `repo-visibility` | github | видимость нужна только для выбора, загружать ли SARIF на GitHub; GitLab показывает Code Quality в MR любого проекта и сам знает видимость (CI_PROJECT_VISIBILITY) |
| `go-library` | `task-version` | github | на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива |
| `go-library` | `stage` | gitlab | стадии — понятие GitLab; в GitHub порядок задан needs |
| `go-service` | `registry-login` | gitlab | на GitHub вход в реестр — готовое действие docker/login-action: токен не проходит через CLI |
| `go-service` | `docker/login-action` | github | вход в ghcr.io готовым действием GitHub вместо task registry-login |
| `go-service` | `ko-image` | gitlab | задача сборки образа на GitLab называется ko-image: image — зарезервированное слово GitLab CI |
| `go-service` | `task-version` | github | на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива |
| `go-service` | `stage` | gitlab | стадии — понятие GitLab; в GitHub порядок задан needs |
| `go-service` | `stage-publish` | gitlab | стадия публикации образа — понятие GitLab; в GitHub порядок задан needs |
| `release` | `gh workflow run` | github | запуск workflow на новом теге: push тега от GITHUB_TOKEN запусков не создаёт, а пайплайн тега на GitLab запускается сам |
| `release` | `release` | gitlab | на GitLab выпуск — одна ручная задача release (обе задачи Taskfile внутри), на GitHub — задачи check и publish |
| `release` | `version` | github | на GitLab версия — переменная VERSION, вводится при запуске ручной задачи |
| `release` | `ci-workflow` | github | проверка CI на коммите — только GitHub; на GitLab проверки — стадии этого же пайплайна |
| `release` | `environment` | github | окружение с защитой и секретами — понятие GitHub; на GitLab защищены ветка main и теги v* |
| `release` | `dispatch-workflow` | github | запуск workflow на теге — только GitHub; пайплайн тега на GitLab запускается сам |
| `release` | `task-version` | github | на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива |
| `release` | `second-ci-url` | github | служебный вход, только выпуск самого ci (второй репозиторий CI) |
| `release` | `skip-second-ci` | github | служебный вход, только выпуск самого ci (второй репозиторий CI) |
| `release` | `assets-task` | github | вложения выпуска (бинарники) публикуются только на GitHub Releases: forge GitLab с вложениями возвращает ошибку, бинарники platform-ci берутся только с GitHub. Снять, когда появится первый проект на GitLab с бинарниками: пакетный реестр, релиз со ссылками и вход assets-task в templates/release.yml |
| `platform-upgrade` | `task-version` | github | на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива |
| `platform-upgrade` | `stage` | gitlab | стадии — понятие GitLab; в GitHub порядок задан needs |

Строки `second-ci-url` и `skip-second-ci` — служебные входы `release.yml` «для выпуска самого ci»; потребителям они не нужны ([выпуск `ci` с зеркалом](#выпуск-ci-с-зеркалом)).

## Первый запуск удалённого Taskfile

- При первом запуске (и после каждого изменения удалённого файла, например при смене `?ref=`) Task спрашивает, доверять ли удалённому Taskfile. Ответ «нет» завершает `task` с кодом 104.
- Чтобы не отвечать на вопрос, доверие можно дать хосту: `task --trusted-hosts github.com lint`. Так делают workflows `ci`. Флаг `--yes` шире (соглашается на любые вопросы), поэтому в CI не используется.
- Скачанные Taskfile кешируются в `.task/` в корне репозитория. Без сети: `task --offline lint` берёт их из кеша.
- Параллельные процессы `task` с git-include на одной машине небезопасны (известное ограничение Task 3.55, проверено 2026-12-21; [go-task/task#3011](https://github.com/go-task/task/issues/3011)). Task клонирует репозиторий include в общий для пользователя каталог кеша (`~/Library/Caches/task/task-git-repos/` на macOS, `~/.cache/task/…` на Linux) и удаляет клон после запуска. Второй процесс в это время падает с `failed to clone repository …` или `stat …/task-git-repos/git/<хеш>/taskfiles/go.yml: no such file or directory`. `--offline` и `TASK_REMOTE_CACHE_DIR` не помогают: кеш `.task/` хранит только текст Taskfile, клон Task делает всё равно. Меры: запускайте `task` по очереди или повторяйте запуск при этих ошибках. Изолировать процессы можно только своим каталогом кеша пользователя: `XDG_CACHE_HOME=<каталог>` на Linux, `HOME=<каталог>` на macOS. На раннерах CI проблемы нет: у каждой задачи один процесс `task`.
- Эталон golangci-lint встроен в CLI `platform-ci`. После первой установки (`.bin/platform-ci` и `.bin/golangci-lint`) `task --offline lint` работает без сети, в том числе с `GOPROXY=off`. Первая установка CLI и инструментов — скачивание с github.com (`go install` — только для ссылки не на тег). Инструмент `govulncheck` собирается `go run` и в офлайн-режиме нужен в кеше Go.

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

## Контракт `.ci-out/`

Задачи пишут отчёты и значения для адаптера CI в каталог `.ci-out/` в корне модуля — всегда, локально и в CI. Каждая задача перед запуском удаляет только свои файлы (задачи идут параллельно). Каталог добавляется в `.gitignore`. Решения и выдержки из документации хостингов — в [ADR 0004](docs/adr/0004-ci-out-contract.md).

`.ci-out/` — публичный артефакт: токены, заголовки и окружение в него не пишутся (тест `TestCIOutHasNoSecrets`).

| Файл | Задача | Формат | Когда отсутствует |
|---|---|---|---|
| `junit.xml` | `test` | JUnit XML (gotestsum) | тесты не запускались (ошибка сборки до gotestsum) |
| `coverage.out` | `test` | профиль покрытия Go | тесты не запускались или упала сборка пакета |
| `coverage.xml` | `test` | Cobertura XML, пути файлов от корня репозитория | нет `coverage.out` |
| `summary/test.md` | `test` | Markdown: итог, тесты/упало/ошибок, покрытие | задачу отменили до отчёта |
| `junit-integration.xml` | `test-integration` | JUnit XML | нет `*_integration_test.go` |
| `summary/test-integration.md` | `test-integration` | Markdown | задачу отменили |
| `integration.env` | `has-integration` | `KEY=value` | никогда (после успешного запуска задачи) |
| `lint.sarif` | `lint` | SARIF 2.1.0, пути от корня репозитория | golangci-lint не запустился (ошибка установки или конфига) |
| `lint.codeclimate.json` | `lint` | Code Climate JSON (GitLab Code Quality), пути от корня репозитория | то же |
| `summary/lint.md` | `lint` | Markdown: число замечаний и таблица файл, строка, линтер, текст (до 1000 строк) | задачу отменили до отчёта |
| `repo-visibility.env` | `repo-visibility` | `KEY=value` | никогда (после запуска задачи; на GitLab задачу адаптер не вызывает) |
| `image.env` | `image` | `KEY=value` | сборка или публикация не удалась |
| `summary/image.md` | `image` | Markdown | то же |
| `summary/proto-breaking.md` | `proto-breaking` | Markdown: пропуск и причина | проверка выполнялась (пишется только при пропуске) |
| `platform-upgrade.env` | `platform-upgrade` | `KEY=value` | нет `.platform.yaml` или ошибка `git ls-remote` |
| `summary/platform-upgrade.md` | `platform-upgrade` | Markdown | то же |
| `summary/release.md` | `release-publish` | Markdown: версия, SHA, адрес релиза | выпуск не состоялся; при `DRY_RUN=true` — что было бы создано |

| Файл | Ключ | Значение |
|---|---|---|
| `integration.env` | `PLATFORM_CI_HAS_INTEGRATION` | `true` или `false` |
| `image.env` | `PLATFORM_CI_IMAGE` | рабочая ссылка на образ: при `PLATFORM_CI_PUSHED=true` — `<репозиторий>@sha256:<digest>`, при `false` — ссылка, которую ko выдал для локального Docker |
| `image.env` | `PLATFORM_CI_IMAGE_TAG` | тег образа (равен версии сборки) |
| `image.env` | `PLATFORM_CI_BUILD_VERSION` | версия сборки: имя тега или `<ветка>-<7 символов SHA>`; вне CI — `git describe` |
| `image.env` | `PLATFORM_CI_PUSHED` | `true` (опубликован) или `false` (загружен в локальный Docker) |
| `repo-visibility.env` | `PLATFORM_CI_REPO_VISIBILITY` | `public`, `private`, `internal` или `unknown` (не удалось определить — адаптер ведёт себя как в непубличном репозитории) |
| `platform-upgrade.env` | `PLATFORM_CI_TEMPLATE_CURRENT`, `PLATFORM_CI_TEMPLATE_LATEST`, `PLATFORM_CI_TEMPLATE_UPGRADE` | версия из `.platform.yaml`, наибольший тег шаблона (пусто — тегов нет), `true`/`false` |

Формат `*.env` одинаково безопасен для `$GITHUB_OUTPUT` и dotenv-отчёта GitLab: строка `KEY=value` на ключ, без пустых строк, комментариев и кавычек; имя — `PLATFORM_CI_[A-Z0-9_]+`; значение — одна строка из `[A-Za-z0-9._:/@+=-]`; файл до 5 КБ. Недопустимое значение CLI не экранирует, а отвергает ошибкой задачи.

Адаптер не падает на отсутствующем необязательном файле: на GitHub шаг выполняется по условию `hashFiles(...) != ''` (вместе с `!cancelled()`, где отчёт нужен и при падении), `actions/upload-artifact` — с `if-no-files-found: ignore`. Обязательные файлы (`image.env` после успешного `task image`, `integration.env` после `task has-integration`) читаются без условия.

На GitLab `.ci-out/` каждой задачи выгружается артефактом (`when: always`, срок — неделя), значения `*.env` отдаёт отчёт dotenv.

**Контрактный тест.** Статический (`internal/workflows`, каждый PR) сверяет пары workflow↔компонент; он же сверяет эту таблицу с эталоном. Рантайм-сверка идёт в самопроверке обоих CI (задача `contract`: `task test-contract`): пути и ключи `*.env` артефактов фикстур сравниваются с эталоном `tests/ci-out.golden` (значения не сравниваются). На GitHub сравнение — по каждой задаче отдельно, на GitLab — по каждой фикстуре на объединении её задач: артефакты задач лежат в одном каталоге. Сообщение называет CI, задачу, а на GitLab — фикстуру, и лишний или недостающий путь или ключ.

## CLI `platform-ci`

Ставится в `.bin/` задачами `ci-install` и `ci-install-service` (готовый бинарник выпуска `ci`). Коды выхода: 0 — успех, 1 — найдено расхождение или проблема, 2 — неверные аргументы или входные файлы. Сообщения — с префиксом `<подкоманда>: `; на GitHub ошибка ещё и печатается аннотацией `::error`. Флаги каждой подкоманды — `platform-ci <подкоманда> -h`.

| Подкоманда | Что делает |
|---|---|
| `lint-config` | собирает `.golangci.yml` из встроенного эталона, `.golangci.platform.yml` (флаг `-platform`) и `.golangci.local.yml` (флаг `-local`) — в этом порядке ([два источника настроек](#два-источника-настроек-платформа-и-автор)) |
| `arch-config` | собирает `.go-arch-lint.yml` из `.go-arch-lint.platform.yml` и необязательного `.go-arch-lint.local.yml`; нет файла платформы — ничего не делает |
| `version-check` | сверяет версию вызванного адаптера CI с `?ref=` include общих Taskfile; ссылка — `job.workflow_ref` GitHub или ссылка компонента GitLab (`<сервер>/<путь>/<компонент>@<тег, SHA или ветка>`) |
| `release-check` | проверка перед выпуском: ветка не ушла вперёд, CHANGELOG, теги (`git ls-remote`), запуск CI на коммите, модуль в `proxy.golang.org` по SHA (вне CI — `HEAD` рабочей копии); в непубличном репозитории и для модулей под `GOPRIVATE` проверка прокси пропускается, видимость не определилась — отказ |
| `repo-visibility` | видимость репозитория в `.ci-out/repo-visibility.env`: из окружения CI (событие GitHub, `CI_PROJECT_VISIBILITY`), без него — API хостинга; ошибка — `unknown` с предупреждением, не падение |
| `release-publish` | повторная проверка тегов и CHANGELOG, тег и релиз через API хостинга, контроль, что тег указывает на проверенный коммит; `--dry-run` — только показать; `--assets-dir` — вложения выпуска (GitHub: черновик, загрузка, публикация; на GitLab — ошибка) |
| `release-notes` | текст раздела версии из CHANGELOG |
| `platform-upgrade` | версия шаблона в `.platform.yaml` против наибольшего тега `vX.Y.Z` шаблона |
| `test-report` | сводка Markdown и Cobertura по JUnit и профилю покрытия; строка `total:` |
| `lint-report` | сводка Markdown по отчёту Code Climate golangci-lint; `--annotations N` — первые N замечаний аннотациями GitHub (остальные — строкой «ещё M», полный список в сводке) |
| `image` | сборка образа ko: версия, репозиторий, метки OCI, `image.env` |
| `registry-login` | вход во встроенный реестр GitLab через `ko login`: `CI_REGISTRY`, `CI_REGISTRY_USER`, `CI_REGISTRY_PASSWORD`; пароль только через stdin, из вывода вычищается |
| `proto-lint` | `buf lint`; нет ни одного `.proto` и нет `buf.yaml` — пропуск со строкой, `buf.yaml` без `.proto` — ошибка |
| `proto-breaking` | `buf breaking` против целевой ветки PR/MR (вне CI — локальной ветки) |
| `tool` | инструменты из манифеста: `run`, `install`, `path`, `list`, `shims` ([Инструменты и `platform-ci`](#инструменты-и-platform-ci)) |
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
| `PLATFORM_CI_REGISTRY_IMAGE` | репозиторий образа во встроенном реестре: `ghcr.io/<owner>/<repo>` строчными на GitHub, `CI_REGISTRY_IMAGE` на GitLab; вне CI пусто |

Операции хостинга (статус CI на коммите, создание релиза) — в `internal/forge`: REST API на стандартной библиотеке, тайм-аут 30 секунд, токен в сообщения об ошибках не попадает. Адрес API — `GITHUB_API_URL` (или флаг `--api-url`), токен — `GH_TOKEN`, затем `GITHUB_TOKEN`. Реализация GitLab: адрес API — `CI_API_V4_URL` (или `--api-url`), токен — `GITLAB_TOKEN` (`PRIVATE-TOKEN`), иначе `CI_JOB_TOKEN`; статус CI публичного проекта читается без токена. Теги и SHA веток читаются `git ls-remote`; в CI токен хостинга передаётся git через `GIT_CONFIG_*`, только если адрес на том же хосте.

## Инструменты и `platform-ci`

Все инструменты и сам `platform-ci` ставятся готовыми бинарниками: компиляции в задачах CI нет. Платформы — `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`; на других инструменты идут через `go run`, `platform-ci` — через `go install`, с записью в логе. Решение о доверии — [ADR 0006](docs/adr/0006-platform-ci-release-binaries.md).

**Порядок самозагрузки:** Task (адаптер) → `platform-ci` (задачи `ci-install`, `ci-install-service`) → инструменты (`platform-ci tool`, по требованию первой задачи, которой они нужны).

**`platform-ci`** берётся из выпуска `ci` того же тега, что `?ref=`: `checksums.txt` и `platform-ci_<os>_<arch>` скачиваются из выпуска, бинарник сверяется с файлом. Выпуск неизменяемый, но хеш закрепить заранее нельзя (бинарник собирается из коммита с тегом), поэтому проверка защищает от повреждения, а не от подмены при выпуске; ссылка не тег (ветка, SHA) — `go install` с записью в логе. Скачивание без токена, до трёх повторов `curl`. Любой сбой скачивания или несовпадение суммы — ошибка, молчаливого перехода на `go install` для тега нет.

**Инструменты** описаны в манифесте `toolset/manifest.yaml` (встроен в `platform-ci` той же версии, сеть для чтения не нужна): gotestsum, golangci-lint, go-arch-lint, buf, ko и govulncheck (только из исходников — у него нет выпусков с вложениями). У каждого закреплены версия и sha256 **файла сумм** выпуска; версию и хеш обновляет Renovate одним изменением. Порядок проверки: файл сумм сверяется с закреплённым хешем, затем архив своей платформы — по строке этого файла. Бинарники лежат в `.bin/tools/<имя>/<версия>/` (каталог — `--dir` или `PLATFORM_CI_TOOLS_DIR`), в `PATH` не попадают; повторный вызов идёт без сети, поэтому `task --offline lint` работает после первой установки.

```sh
.bin/platform-ci tool list                       # итоговый манифест: источник, способ для платформы, установлен ли
.bin/platform-ci tool install                    # предзагрузка всех бинарников (или перечисленных)
.bin/platform-ci tool path golangci-lint         # поставить и напечатать путь
.bin/platform-ci tool run gotestsum -- --version # поставить и запустить вместо себя (код выхода и сигналы — инструмента)
.bin/platform-ci tool shims --out .bin/tool-shims # обёртки «<имя> → tool run <имя>» для PATH (generate-check)
```

`tool shims` ничего не скачивает: обёртка вызывает `tool run` с абсолютными путями манифеста, обоих дополнений и каталога, и инструмент ставится при первом вызове. Обёртки инструментов, которых больше нет в манифесте, удаляются, другие файлы каталога не трогаются. Скачивание видно в stderr (stdout не меняется): в терминале — полоса в одну строку (инструмент, версия, скачано/всего МБ, проценты; без `Content-Length` — счётчик), по окончании её заменяет итог `platform-ci tool: <инструмент> vX.Y.Z — скачан и проверен, N МБ, T с`; не в терминале (CI, перенаправление, `CI`, `NO_COLOR`, `TERM=dumb`) — строка `скачиваю <инструмент> vX.Y.Z, N МБ` и строка итога. Перед `go run` — строка `собираю <инструмент> vX.Y.Z из исходников, это займёт минуты`. Уже стоящий инструмент ничего не печатает. `ci-install` так же: в терминале счётчик скачанного `platform-ci`, иначе `ci-install: скачиваю platform-ci vX.Y.Z <os>/<arch>`, затем `ci-install: platform-ci vX.Y.Z — скачан и проверен, <os>/<arch>, N МБ, T с`.

Коды выхода: 0 — успех (`run` — код инструмента), 1 — скачивание не удалось, хеш не совпал, вложения нет в файле сумм, `path` для инструмента только из исходников, 2 — неверные аргументы, неизвестный инструмент, ошибка манифеста или дополнения. Если github.com недоступен, ошибка называет файл, адрес и ответ сервера.

**`.platform-tools.yaml`** в каталоге модуля (рядом с `Taskfile.yml`) дополняет или перекрывает манифест. Формат — как у `toolset/manifest.yaml`, поля `name`, `version`, `go_package` обязательны, для бинарника ещё `repo`, `checksums_sha256`, `checksums`, `asset`, `binary` (необязательны `format`, `os`, `arch`, `platforms`). Строка `checksums_sha256` стоит сразу за строкой `version` с маркером `# renovate-pair: datasource=github-release-attachments depName=<owner>/<repo>`: так Renovate обновляет пару. Запись с новым `name` добавляется, запись с существующим `name` заменяет встроенную целиком (поля не сливаются), удалить встроенный инструмент нельзя. Пример:

```yaml
tools:
  - name: gotestsum
    repo: gotestyourself/gotestsum
    version: v1.13.0 # renovate-pair: datasource=github-release-attachments depName=gotestyourself/gotestsum
    checksums_sha256: 458ffc57425448884ed0bd9b5cb397a5fc95d7290b2cd379378916ebb36f8c72
    checksums: gotestsum-{{.Version}}-checksums.txt
    asset: gotestsum_{{.Version}}_{{.OS}}_{{.Arch}}.tar.gz
    binary: gotestsum
    go_package: gotest.tools/gotestsum
```

**`.platform-tools.platform.yaml`** — второе необязательное дополнение того же формата, файл платформы ([два источника настроек](#два-источника-настроек-платформа-и-автор)). Порядок: встроенный манифест → `.platform-tools.platform.yaml` → `.platform-tools.yaml`. Запись автора с тем же `name` перекрывает запись платформы целиком; повтор `name` внутри одного файла — ошибка (код 2). `tool list` в колонке «ИСТОЧНИК» пишет `встроенный`, `платформа` или `дополнение`. Пути меняются общими флагами `--platform-overlay` и `--overlay`. Renovate (пресет `default`) обновляет пары в обоих файлах.

Для отладки `tool run --version V <имя>` запускает ту же версию через `go run` (хеша нет, строка в логе называет причину). Постоянное перекрытие версии — только записью в `.platform-tools.yaml`.

**Требование к сети:** исходящий доступ к `github.com` и CDN вложений выпусков (раньше хватало `proxy.golang.org`). Режима «только из исходников» нет.

**Требование к окружению:** `ci-install` по тегу вызывает `curl` и `sha256sum` (или `shasum`), поэтому они нужны на машине разработчика и в образе CI. Образы `golang:` на Debian (их используют компоненты платформы) и раннеры GitHub их содержат. В `golang:*-alpine` `curl` нет: в собственных задачах на таком образе его нужно поставить (`apk add curl`). Зеркало выпусков — будущая работа: точка подключения — переменная `PLATFORM_CI_RELEASES_URL` у `ci-install` (адрес вложений выпусков `ci`).

## Задачи Taskfile

### `taskfiles/go.yml`

| Задача | Что делает |
|---|---|
| `lint` | `lint-install` и `lint-config`, затем `.bin/golangci-lint run ./...`: текст в stdout, `.ci-out/lint.sarif` и `.ci-out/lint.codeclimate.json` за один запуск, затем `platform-ci lint-report` — `.ci-out/summary/lint.md` (и при замечаниях); `LINT_ARGS` дописываются к команде, `LINT_ANNOTATIONS=N` — первые N замечаний аннотациями GitHub (по умолчанию 0) |
| `repo-visibility` | `platform-ci repo-visibility`: видимость репозитория в `.ci-out/repo-visibility.env` (адаптер GitHub загружает SARIF только при `public`) |
| `lint-install` | `platform-ci tool install golangci-lint` (версия и хеш — манифест), затем жёсткая ссылка (при неудаче — копия) `./.bin/golangci-lint`: путь постоянный, на нём ключ кеша golangci-lint в адаптерах |
| `lint-config` | собирает `.golangci.yml` из встроенного эталона, `.golangci.platform.yml` и `.golangci.local.yml` (`platform-ci lint-config`, без сети; файлов может не быть) |
| `ci-install` | ставит `platform-ci` в `./.bin`: при удалённом include и `?ref=` вида `vX.Y.Z` — бинарник из выпуска `ci` того же тега (`checksums.txt` и `platform-ci_<os>_<arch>`, сверка sha256; любой сбой — ошибка, `go install` не вызывается); ссылка не тег или платформа вне `linux`/`darwin` × `amd64`/`arm64` — `go install` с записью в логе; при локальном include — `go build` из рабочей копии; один раз за запуск `task`, запись атомарная |
| `version-check` | `platform-ci version-check`: версия вызванного адаптера CI = `?ref=` include общих Taskfile; переменные `WORKFLOW_REF`, `WORKFLOW_SHA` (обязательны), `ALLOWED_REPOS` (по умолчанию `CI_REPOS` — адреса `ci` на GitHub и в зеркале GitLab) |
| `release-check` | `platform-ci release-check`: ветка `BRANCH` на сервере не ушла вперёд, CHANGELOG, теги (`git ls-remote`), все запуски `CI_WORKFLOW` на коммите успешны (незавершённые ждёт до 10 минут), модуль в `proxy.golang.org` по SHA; переменные `VERSION` (обязательна), `BRANCH` (`main`), `CI_WORKFLOW` (пусто — без проверки CI), `SHA`, `REPO_URL`, `TAGS_FILE`, `RELEASE_PROXY_CHECK` |
| `release-publish` | `platform-ci release-publish`: тег и релиз на хостинге, `.ci-out/summary/release.md`; переменные `VERSION` (обязательна), `DRY_RUN`, `SHA`, `REPO_URL`, `SECOND_CI_SKIPPED`, `ASSETS_DIR` |
| `release-notes` | `platform-ci release-notes`: текст раздела версии из `CHANGELOG.md` в stdout; переменная `VERSION` |
| `test` | юнит-тесты с `-race` через gotestsum (`platform-ci tool run`): `.ci-out/junit.xml`, `coverage.out`, `coverage.xml`, `summary/test.md` и строка `total:`; отчёт пишется и при падении тестов, код выхода тестов сохраняется |
| `test-integration` | интеграционные тесты (`-tags integration`, файлы `*_integration_test.go`): `.ci-out/junit-integration.xml`, `summary/test-integration.md`; без таких файлов — успешно, Go не нужен |
| `cover` | покрытие по функциям (нужен `.ci-out/coverage.out` от `test`) |
| `vuln` | govulncheck (из исходников, `go run`) по модулю (и по `tools/go.mod`, если есть); код 3 при находке |
| `tidy` | `go mod tidy` (и в `tools/`, если есть) |
| `tidy-check` | `go mod tidy -diff`: падает, если tidy что-то меняет, с подсказкой «выполните `go mod tidy` в <каталог> и закоммитьте go.mod и go.sum» (каталог модуля от корня репозитория) |
| `generate` | `go generate ./...`. Инструменты манифеста доступны командам `go:generate` по имени (`//go:generate buf generate`): обёртки `platform-ci tool shims` в `.bin/tool-shims` стоят первыми в `PATH`, версия — из манифеста и дополнений, скачивание — при первом вызове |
| `generate-check` | задача `generate`, затем падает, если изменились отслеживаемые файлы или появились новые (`.bin/` и `.go/` не считаются) |
| `deps-outdated` | какие зависимости можно обновить (`go list -m -u all`) |
| `has-integration` | печатает `true`/`false` — есть ли `*_integration_test.go` — и пишет `.ci-out/integration.env`; код всегда 0 |

| Переменная | Значение по умолчанию | Назначение |
|---|---|---|
| `LINT_ARGS` | пусто | дополнительные аргументы golangci-lint, например `task lint LINT_ARGS=--fix` |
| `PLATFORM_MODULE_PREFIX` | `github.com/a1exv1/go-platform-` | префикс путей модулей платформы: им нельзя отключать правила эталона |
| `GOIMPORTS_LOCAL_PREFIX` | пусто | `goimports.local-prefixes`; пусто — `github.com/a1exv1/go-platform` для модуля платформы, иначе путь модуля |
| `RELEASE_PROXY_CHECK` | `true` | `false` — не проверять модуль в `proxy.golang.org` (приватные репозитории) |
| `TEST_TITLE` | `test` | заголовок `summary/test.md`, например `test, Go 1.27.5` |
| `TEST_INTEGRATION_TIMEOUT` | `10m` | срок `go test -timeout` задачи `test-integration` (длительность Go); адаптеры передают вход `integration-timeout-minutes` |
| `SECOND_CI_SKIPPED` | `false` | для `release-publish` самого `ci`: `true` — дописать в Release «Адаптер GitLab в этой версии не проверен.» |
| `ASSETS_DIR` | пусто | для `release-publish`: каталог вложений выпуска — все обычные файлы и обязательный `checksums.txt`, покрывающий остальные; пусто — выпуск без вложений. Только GitHub |
| `PLATFORM_CI_RELEASES_URL` | `https://github.com/a1exv1/go-platform-ci/releases/download` | адрес вложений выпусков `ci` для `ci-install`: `<адрес>/<тег>/<файл>`. Нужен тесту и остаётся точкой для будущего зеркала выпусков |
| `PLATFORM_CI_INSTALL_REF` | пусто | служебная, только для тестов: ссылка для `ci-install` вместо `?ref=` |

Задачи выполняются с `GOTOOLCHAIN=local`. Инструменты запускаются через `platform-ci tool run` из готовых бинарников (исключение — govulncheck: `go run`, у него нет выпусков с вложениями); версии и хеши лежат в манифесте `ci`, их поднимает Renovate, потребитель получает их с новой версией `ci`. Переменных вида `*_VERSION` для инструментов нет: версию меняет запись в `.platform-tools.yaml` ([Инструменты и `platform-ci`](#инструменты-и-platform-ci)). Переменные передаются в командной строке: `task lint GOIMPORTS_LOCAL_PREFIX=example.com`.

Своя задача с именем общей (например, `generate`) в `Taskfile.yml` рядом с include `flatten: true` — ошибка Task `Found multiple tasks (generate) included by "go"`. Удалите свою задачу или исключите общую: `excludes: [generate]` в include. С `excludes` общие задачи, которые вызывают `generate` (`generate-check`), вызывают вашу.

### `taskfiles/service.yml`

| Задача | Что делает |
|---|---|
| `arch-lint` | `platform-ci arch-config` (есть `.go-arch-lint.platform.yml` — собирает `.go-arch-lint.yml`, нет — ничего не делает), затем `go-arch-lint check` (`platform-ci tool run`) по `.go-arch-lint.yml` |
| `proto-lint` | `platform-ci proto-lint`: `buf lint` по `buf.yaml`. Нет ни одного `.proto` (отслеживаемого или нового неигнорируемого) и нет `buf.yaml` — пропуск со строкой `proto-lint: нет .proto и buf.yaml — сервис без proto, проверка пропущена`; `buf.yaml` без `.proto` — ошибка |
| `proto-breaking` | `platform-ci proto-breaking`: `buf breaking` в PR/MR — против целевой ветки (`origin/<ветка>`, нужна история), вне CI — против локальной ветки `BASE`; `BUF_AGAINST` перекрывает всё. Нет `.proto` в базе или CI не в PR/MR — пропуск со сводкой |
| `image` | `platform-ci image`: образ ko главного пакета, `.ci-out/image.env` и `summary/image.md`; последняя строка stdout ko — ссылка на образ |
| `platform-upgrade` | `platform-ci platform-upgrade`: версия шаблона в `.platform.yaml` против наибольшего тега `vX.Y.Z` шаблона (`TEMPLATE_URL`) или `LATEST`; печатает `current=… latest=… upgrade=true\|false`, пишет `.ci-out/platform-upgrade.env` и сводку |
| `ci-install-service` | то же, что `ci-install` из `go.yml` (те же правила скачивания): одноимённые задачи двух include с `flatten` Task не допускает |

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `PLATFORM_CI_RELEASES_URL`, `PLATFORM_CI_INSTALL_REF` | как у `go.yml` | для `ci-install-service` |
| `KO_BASE_IMAGE` | `gcr.io/distroless/static-debian13:nonroot` | базовый образ |
| `BUF_AGAINST` | пусто | с чем сравнивает `proto-breaking`; перекрывает выбор базы |
| `BASE` | `main` | ветка для `proto-breaking` вне CI |
| `MAIN_PACKAGE` | единственный каталог в `./cmd/` | главный пакет образа; если каталогов не один — ошибка с подсказкой |
| `BUILDINFO_PACKAGE` | `github.com/a1exv1/go-platform-core/buildinfo` | пакет, в `version` и `commit` которого ldflags пишут версию и коммит |
| `VERSION` | тег; `<ветка>-<7 символов SHA>`; вне CI — `git describe --tags --always --dirty` | версия сборки и тег образа (символы вне `[A-Za-z0-9_.-]` заменяются на `-`) |
| `COMMIT` | SHA запуска CI, вне CI — `git rev-parse HEAD` | коммит сборки |
| `IMAGE_REPO` | по хостингу | репозиторий образа целиком; перекрывает всё |
| `IMAGE_NAME` | пусто | имя образа: на GitHub — `ghcr.io/<owner>/<IMAGE_NAME>`, на GitLab — `$CI_REGISTRY_IMAGE/<IMAGE_NAME>`; без него — `ghcr.io/<owner>/<repo>` или `$CI_REGISTRY_IMAGE`; вне CI — `ko.local/<IMAGE_NAME или имя пакета>` |
| `PUSH` | `false` | `false` — загрузить в локальный Docker, `true` — опубликовать (вне CI нужен `IMAGE_REPO`) |
| `KO_ARGS` | пусто | дополнительные аргументы `ko build`, например `--platform=linux/arm64` |
| `TEMPLATE_URL` | `https://github.com/a1exv1/go-platform-template.git` | git-адрес шаблона для `platform-upgrade` |
| `LATEST`, `PLATFORM_FILE` | пусто, `.platform.yaml` | для `platform-upgrade`: версия без обращения к git; файл платформы |

`image` собирает с `CGO_ENABLED=0` под `linux/amd64` (платформа ko по умолчанию). Тег образа — версия сборки; метки OCI `org.opencontainers.image.revision`, `.version` и, в CI, `.source` (адрес репозитория) ставит CLI.

## Workflows: входы и выходы

Типы входов GitHub — только `string`, `number`, `boolean`, поэтому матрица Go передаётся строкой JSON. Входы с пометкой «служебный» нужны для проверок самого `ci`; потребителям они не нужны.

Кеш Go (`~/.cache/go-build`, `~/go/pkg/mod`) — у каждой задачи свой: ключ `<задача>-<ОС>-<версия Go>-<хеш всех go.sum>`, запасной ключ — только та же задача без хеша (у матрицы `test` версия Go в ключе своя). Кеш читают все запуски (`actions/cache/restore`), а пишет (`actions/cache/save`) только запуск на ветке репозитория по умолчанию: PR, в том числе из форков, кеш `main` не меняют. `setup-go` вызывается с `cache: false`. Задача с токеном на запись (выпуск, публикация, открытие PR/MR) кеш не читает и не пишет; `platform-upgrade` — тоже без кеша. Кеш golangci-lint задачи `lint` — по тому же правилу.

### `go-library.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `go-versions` | string | `""` | матрица Go для `test`, строка JSON-массива; пусто — `["1.26.12","1.27.5"]` (`GO_OLDSTABLE`, `GO_STABLE` в workflow) |
| `go-version` | string | `""` | версия Go для остальных задач; пусто — `1.27.5` (`GO_STABLE`) |
| `working-directory` | string | `"."` | каталог модуля относительно корня репозитория |
| `task-version` | string | `"3.55.0"` | версия Task |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |
| `integration-timeout-minutes` | number | `10` | срок `go test` задачи `integration`, минуты (`TEST_INTEGRATION_TIMEOUT`). Задача GitHub ограничена 360 минутами по умолчанию, поэтому вход — до 300. В компоненте GitLab срок задачи — вход плюс 15 минут (`timeout`); он может быть выше срока проекта, но не выше срока раннера |
| `schedule-only` | boolean | `false` | служебный: вести себя как запуск по расписанию (только `vuln`) |
| `artifact-prefix` | string | `""` | служебный: префикс имён артефактов |
| `go-private` | string | `""` | `GOPRIVATE` — шаблоны путей своих приватных модулей через запятую ([Приватный репозиторий](#приватный-репозиторий)) |

| Секрет | Обязателен | Назначение |
|---|---|---|
| `go-private-token` | нет | токен на чтение репозиториев модулей из `go-private`; git получает его только от сервера этого хостинга |

Выходов нет.

| Задача | Что делает | Права |
|---|---|---|
| `setup` | версии Go выражениями адаптера (вход или `GO_OLDSTABLE`/`GO_STABLE`) — матрице нужны выходы задачи | нет |
| `version-check` | `task version-check`: версия вызова workflow = `?ref=` общих Taskfile в `Taskfile.yml`; ссылка адаптера — `job.workflow_ref`; допустимые адреса `ci` — оба по умолчанию (переменная `CI_REPOS` в `taskfiles/go.yml`), адаптер их не передаёт | `contents: read` |
| `lint` | `task repo-visibility`, `task lint LINT_ANNOTATIONS=10` (первые 10 замечаний — аннотациями; problem matcher `go` из `setup-go` перед этим снимается, иначе на строку пришлись бы две аннотации); `summary/lint.md` — в сводку задачи; `.ci-out/lint.sarif` — в code scanning только в публичном репозитории (кроме PR из форков), иначе шаг-пропуск со строкой в логе и сводке | `contents: read`, `security-events: write` |
| `tidy` | `task tidy-check` | `contents: read` |
| `generate` | `task generate-check` | `contents: read` |
| `test (go X)` | `task test` по матрице; `summary/test.md` — в сводку задачи, `.ci-out/` — артефактом `test-go<версия>` | `contents: read` |
| `integration` | `task has-integration`, Go ставится, только если есть `*_integration_test.go`; `task test-integration`; сводка и `junit-integration.xml` артефактом `test-integration` | `contents: read` |
| `vuln` | `task vuln` | `contents: read` |

По расписанию (`schedule`) выполняется только `vuln`. Устаревшие запуски отменяются только в PR.

### `go-service.yml`

Всё из `go-library.yml` (задача `library` вызывает его из того же коммита `ci` и передаёт ему `go-private` и секрет `go-private-token`; у `go-service.yml` они те же), плюс `arch-lint`, `proto`, `image`/`image-publish`.

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `go-versions` | string | `""` | как в `go-library.yml` |
| `go-version` | string | `""` | как в `go-library.yml` |
| `working-directory` | string | `"."` | как в `go-library.yml` |
| `task-version` | string | `"3.55.0"` | как в `go-library.yml` |
| `trusted-hosts` | string | `github.com` | как в `go-library.yml` |
| `main-package` | string | `""` | главный пакет образа, например `./cmd/app`; пусто — единственный каталог в `./cmd/` |
| `buildinfo-package` | string | `"github.com/a1exv1/go-platform-core/buildinfo"` | пакет для ldflags `version` и `commit` |
| `image-name` | string | `""` | имя образа после `ghcr.io/<owner>/`; пусто — имя репозитория (переменная `IMAGE_NAME` задачи `image`) |
| `publish` | boolean | `true` | публиковать образ при push или `workflow_dispatch` по `main` и тегам `v*` |
| `integration-timeout-minutes` | number | `10` | как в `go-library.yml` |
| `schedule-only` | boolean | `false` | служебный, как в `go-library.yml` |
| `artifact-prefix` | string | `""` | служебный, как в `go-library.yml` |

| Выход | Значение |
|---|---|
| `image` | опубликованный образ `ghcr.io/<owner>/<image-name>@sha256:…`; пусто, если не публиковали |
| `version` | версия сборки: имя тега или `<ветка>-<7 символов SHA>`; заполнена и без публикации |

| Задача | Что делает | Права |
|---|---|---|
| `library` | вызов `go-library.yml` со всеми входами | `contents: read`, `security-events: write` |
| `arch-lint` | `task arch-lint` | `contents: read` |
| `proto` | `task proto-lint`; в PR — `task proto-breaking` против целевой ветки (пропуск со сводкой и notice, если в ней ещё нет `.proto`) | `contents: read` |
| `image` | `task image PUSH=false`, когда публикация не положена | `contents: read` |
| `image-publish` | `task image PUSH=true` после успеха `library`, `arch-lint`, `proto` | `contents: read`, `packages: write` |

Правило публикации — в адаптере: образ публикуется, если вход `publish` равен `true`, запуск — push или ручной (`workflow_dispatch`), а ref — ветка `main` или тег `v*`; публикация ждёт все проверки. В остальных случаях образ только собирается. Версию сборки, репозиторий, тег и метки OCI вычисляет `task image` ([переменные](#taskfilesserviceyml)); `IMAGE_REPO` в `env` вызывающей задачи перекрывает репозиторий. Образ — только `linux/amd64`.

### `release.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `version` | string | обязателен | версия выпуска `vX.Y.Z` |
| `ci-workflow` | string | `ci.yml` | файл workflow CI, все запуски которого по push в `main` на коммите должны быть успешными (незавершённые `release-check` ждёт до 10 минут) |
| `environment` | string | `release` | окружение задачи `publish` |
| `dispatch-workflow` | string | `""` | файл workflow (с `on: workflow_dispatch`), который запускается на новом теге, например `ci.yml` у сервиса; пусто — не запускать |
| `proxy-check` | boolean | `true` | до создания тега `proxy.golang.org` должен отдать модуль по SHA коммита; в непубличном репозитории и для модулей под `GOPRIVATE` проверка пропускается сама (путь модуля наружу не отправляется); `false` — не проверять никогда |
| `go-private` | string | `""` | `GOPRIVATE` и секрет `go-private-token` — как у `go-library.yml` (нужны задаче `assets-task`, если она собирает код с приватными зависимостями) |
| `go-version` | string | `""` | версия Go для `platform-ci`; пусто — директива `go` из `go.mod` |
| `task-version` | string | `"3.55.0"` | версия Task |
| `second-ci-url` | string | `""` | служебный, для выпуска самого `ci`: адрес проекта второго CI (зеркало на GitLab); его пайплайн на SHA выпуска должен быть успешным; пусто — без проверки |
| `skip-second-ci` | boolean | `false` | служебный, для выпуска самого `ci`: выпустить без проверки второго CI; в Release добавляется строка «Адаптер GitLab в этой версии не проверен.» |
| `assets-task` | string | `""` | задача Taskfile, которая собирает вложения выпуска в `dist/`; шаг `task <assets-task> VERSION=…` идёт перед `release-publish` без токена в окружении, `release-publish` получает `ASSETS_DIR=dist`; пусто — выпуск без вложений. Нужен выпуску самого `ci` (бинарники `platform-ci`), потребителям — только если их выпуск несёт вложения |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |

Проверки и выпуск — задачи `release-check` и `release-publish` общего Taskfile, то есть CLI той версии `ci`, что в `?ref=` Taskfile репозитория. Запуск `dispatch-workflow` на теге — `gh workflow run`: операция только GitHub (на GitLab пайплайн тега запускается сам).

Выходов нет. Задачи: `check` (`contents: read`, `actions: read`) и `publish` (`contents: write`, `actions: write`, в окружении `environment`).

### `platform-upgrade.yml`

| Вход | Тип | По умолчанию | Назначение |
|---|---|---|---|
| `template-url` | string | `https://github.com/a1exv1/go-platform-template.git` | git-адрес шаблона, чьи теги `vX.Y.Z` сравниваются с `.platform.yaml` |
| `new-version` | string | `""` | версия генератора (пока не используется) |
| `working-directory` | string | `.` | каталог сервиса с `.platform.yaml` и `Taskfile.yml` |
| `go-version` | string | `""` | версия Go для `platform-ci`; пусто — директива `go` из `go.mod` сервиса |
| `task-version` | string | `"3.55.0"` | версия Task |
| `trusted-hosts` | string | `github.com` | хосты удалённых Taskfile, которым `task` доверяет без вопроса (`--trusted-hosts`), через запятую |

| Выход | Значение |
|---|---|
| `current` | версия шаблона в `.platform.yaml` |
| `latest` | наибольший тег `vX.Y.Z` шаблона; пусто, если тегов нет |
| `upgrade` | `true`, если `latest` новее `current` |

Задача `upgrade` (`contents: read`). Нет `.platform.yaml` или поля `template` — ошибка; шаблон недоступен — ошибка, а не «обновления нет»; у шаблона нет тегов — успешно, `upgrade=false`. Приватный шаблон на том же хостинге читается токеном задачи.

## Пресеты Renovate

Подключение: `github>a1exv1/go-platform-ci//renovate/<имя>#vX.Y.Z`.

| Пресет | Для кого | Что делает |
|---|---|---|
| `default` | основа остальных | `config:recommended`, `:configMigration`, `semanticCommits: enabled` (заголовки `chore(deps): …` и в репозитории с короткой историей), `minimumReleaseAge: 3 days` — кроме пакетов `a1exv1/go-platform-*` (теги `ci`, компоненты GitLab, Go-модули платформы: без задержки); `ignorePaths` — как в `config:recommended`, но без `**/examples/**`: модуль `examples/` читается вместе с корнем; regex-менеджеры для строк `# renovate:` в workflows и Taskfile, для манифеста инструментов (`toolset/manifest.yaml`) и дополнения потребителя (`.platform-tools.yaml`): пара «версия + хеш файла сумм выпуска» обновляется одним изменением, для `?ref=` в include Taskfile `ci` (любой `Taskfile.yml`, в том числе `examples/Taskfile.yml`) и для тега пресета в `renovate.json`; группы `go toolchain`, `golangci-lint`, `go-platform-ci`; мажорные обновления любых зависимостей — только после подтверждения в Dependency Dashboard; `postUpdateOptions: [gomodTidyAll]` — `go mod tidy` в обновлённом модуле и во всех модулях, которые ссылаются на него локальным `replace` (`examples/` библиотеки): PR бота приходит с прибранным `examples/go.sum`, даже если зависимость в `examples` есть только в `go.sum` (ADR 0010) |
| `library` | библиотеки | `default`, но ни один `go.mod` (корень и `examples/`) не обновляется (минимальные версии зависимостей). Исключение — PR `[SECURITY]` об уязвимостях, для прямых и косвенных зависимостей: они принимаются; уязвимость поднимается в корне и в `examples/go.mod` одной веткой, `go mod tidy` выполняется в обоих модулях (`gomodTidyAll`). Зависимость, которая есть только в `examples/go.mod`, обновляется так же, как зависимость корня: только при уязвимости |
| `service` | сервисы | `default`, плюс все модули `github.com/a1exv1/go-platform-*` обновляются в сервисе одной группой `go-platform modules`, одним PR (ADR 0008 шаблона); набор версий проверяет CI сервиса |
| `template` | шаблон сервисов | `default` без исключений |

Политика Go: патчи — одной группой `go toolchain` (`separateMinorPatch: true`: без него Renovate кладёт патч в минорное обновление, и он выключается вместе с минором); минорные версии Renovate не предлагает (новую версию Go добавляют руками в матрицу N-1 и N); мажорные — только после подтверждения в Dependency Dashboard. Версию Task во входе `task-version` (`setup-task`) Renovate берёт из релизов `go-task/task` без префикса `v`; в компонентах GitLab `PLATFORM_CI_TASK_VERSION` хранит тег с `v` (по нему Renovate находит выпуск для пары с sha256 архива). Actions закреплены полным SHA с тегом в комментарии, Renovate обновляет SHA и комментарий вместе.

Версия `ci` в вызовах workflow, в ссылках на компоненты GitLab, в `?ref=` Taskfile и в теге пресета поднимается одним PR (группа `go-platform-ci`), иначе `version-check` упадёт на расхождении. Пресеты читают также `templates/**` и `.gitlab-ci.yml` (версии Go, образ `docker`, пара версия + хеш архива Task). На GitLab Renovate запускается своим `renovate-runner` ([подключение](#остальные-файлы)).

PR об обновлениях и уязвимостях открывает только Renovate. В репозитории потребителя `.github/dependabot.yml` не создавать, «Dependabot security updates» держать выключенными, а «Dependency graph» и «Dependabot alerts» — включёнными. Оповещения Dependabot — источник `vulnerabilityAlerts` для Renovate. Если включить и PR Dependabot, на одно оповещение придут два PR, и PR Dependabot не приберёт `examples/` (локальный `replace`; ADR 0010).

Адрес `ci`, допустимый для `version-check`, по умолчанию — оба: GitHub и зеркало GitLab. Форк `ci` с другим адресом не пройдёт `version-check`, пока в `ALLOWED_REPOS` не указан его адрес.

## Выпуск

Выпуск — кнопкой: `release.yml` сначала проверяет, потом создаёт тег и GitHub Release. Тег, попавший в `proxy.golang.org`, заменить нельзя, поэтому все проверки идут до создания тега.

### Порядок

1. В PR в `main` добавить в `CHANGELOG.md` раздел `## [X.Y.Z] - YYYY-MM-DD` и обновить ссылки внизу. Дата — день запуска выпуска **по UTC**, а не по местному времени: вечером по Москве (UTC+3) после 21:00 UTC уже наступил следующий день, а утром до 03:00 — ещё предыдущий. Ошибка `release-check` называет ожидаемую дату.

   ```markdown
   [Unreleased]: https://github.com/<owner>/<repo>/compare/vX.Y.Z...HEAD
   [X.Y.Z]: https://github.com/<owner>/<repo>/compare/vA.B.C...vX.Y.Z
   ```

   Для первого выпуска — `[X.Y.Z]: https://github.com/<owner>/<repo>/releases/tag/vX.Y.Z`.

   Текст релиза — раздел до следующего заголовка `## ` или до первой строки-определения ссылки `[x]: …`, что встретится раньше. Такая строка внутри раздела обрежет текст релиза: ссылки в разделе пишите встроенными, `[текст](url)`.
2. Слить PR. Дожидаться `ci.yml` на коммите в `main` не обязательно: `release-check` ждёт незавершённые запуски до 10 минут (`--ci-wait`, опрос каждые 20 с). Упавший запуск — отказ сразу; если время вышло, ошибка называет коммит и адрес запуска: «дождитесь CI на <sha>: <url>».
3. Запустить выпуск на ветке `main`:

   ```sh
   gh workflow run release.yml --ref main -f version=vX.Y.Z
   ```

`release.yml` проверяет:
- запуск идёт на `main`, и `main` с тех пор не ушёл вперёд;
- формат `vX.Y.Z`, тега ещё нет, версия больше наибольшего существующего тега;
- в CHANGELOG есть непустой раздел с датой запуска (UTC) и ссылки `[X.Y.Z]` и `[Unreleased]`;
- `proxy.golang.org` отдаёт модуль по SHA проверяемого коммита (`go mod download` с проверкой по `sum.golang.org`): тег модуля, который прокси не примет, потребители скачать не смогут, а заменить тег нельзя. Модуль под `GOPRIVATE`, `GONOPROXY` или `GONOSUMDB` (из окружения или `go env -w`) не проверяется и вовне не запрашивается; приватному репозиторию — вход `proxy-check: false`. Частая причина отказа — в корневом модуле нет Go-кода (ADR 0003);
- все запуски `ci.yml` по push в `main` на этом коммите завершены успешно (после слияния их бывает несколько; повтор упавших задач — тот же запуск).

Ссылки в CHANGELOG принимаются в формах GitHub (`/compare/`, `/releases/tag/`) и GitLab (`/-/compare/`, `/-/releases/`, `/-/tags/`).

Затем задача `publish` в окружении `release` выполняет `task release-publish`: повторяет проверку тегов и CHANGELOG и создаёт через API релиз `vX.Y.Z` на проверенном SHA с текстом раздела CHANGELOG. После этого `git ls-remote` проверяет, что тег `vX.Y.Z` указывает на проверенный коммит; если тег успели создать раньше на другом коммите, релиз оказался на чужом теге — шаг падает, нужны ручные действия. Если задан `dispatch-workflow`, она затем запускает этот workflow на теге (`gh workflow run <файл> --ref vX.Y.Z`); у сервиса так публикуется образ `vX.Y.Z`. Если запуск не удался, выпуск уже сделан: запустите workflow на теге вручную.

Локально тот же выпуск проверяется без изменений на сервере: `task release-check VERSION=vX.Y.Z` и `GH_TOKEN=$(gh auth token) task release-publish VERSION=vX.Y.Z DRY_RUN=true`.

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

Обязательные проверки для `main`. Имена задач вложенного вызова зависят от версий Go (`ci / test (go 1.27.5)`) и меняются при обновлении. Удобнее одна итоговая задача в `ci.yml` потребителя, как `ci-ok` в этом репозитории. Она идёт на метке без версии `ubuntu-slim`: ей не важна версия ОС, Renovate такую метку не обновляет, а версию раннера настоящих задач выбирает `ci` в переиспользуемых workflows.

```yaml
  ci-ok:
    if: always()
    needs: [ci]
    runs-on: ubuntu-slim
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

Выпуск `ci` несёт вложения: `release-ci.yml` передаёт `assets-task: dist` и точную версию Go (литерал `go-version`, равный `DIST_GO_VERSION` корневого Taskfile). Задача `dist` собирает `platform-ci_<os>_<arch>` для `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64` и `dist/checksums.txt`, затем `dist-check` проверяет их до публикации. Release создаётся атомарно: черновик, загрузка вложений, публикация (тег появляется при публикации). После выпуска `ci.yml` на теге запускает задачу `release-assets`: вложения скачиваются, сверяются с `checksums.txt`, `dist` пересобирается из исходника тега тем же Go и должен совпасть побайтно. Выпуск `ci` требует включённых в репозитории **Immutable releases**; выключение меняет модель доверия ([ADR 0006](docs/adr/0006-platform-ci-release-binaries.md)).

### Выпуск `ci` с зеркалом

Каждая версия `ci` выходит на двух хостингах: тег на GitHub и тот же тег на том же SHA в зеркале `gitlab.com/a1exv1/go-platform-ci`, где публикуется релиз каталога CI/CD. Порядок:

1. PR с CHANGELOG слит в `main`; `ci.yml` на `main` зелёный. Workflow `mirror.yml` отправляет каждый push в `main` в зеркало (`task mirror-push REF=refs/heads/main`, без `--force`; расхождение — ошибка).
2. `main` в зеркале стоит на SHA выпуска: сверьте `git ls-remote` обоих адресов.
3. Самопроверка в зеркале зелёная на этом SHA. Пайплайн зеркала сам идёт на push в `main` только при правке `templates/**` и `.gitlab-ci.yml`, поэтому перед выпуском запустите его вручную: `glab ci run -R a1exv1/go-platform-ci -b main` или кнопка Run pipeline.
4. `gh workflow run release-ci.yml --ref main -f version=vX.Y.Z`. `release-check` требует успешного пайплайна зеркала на SHA выпуска (`none` и `pending` — отказ с командой запуска). Квота GitLab исчерпана — вход `skip-second-ci=true`: выпуск идёт без проверки, а в тексте Release и в `summary/release.md` будет строка «Адаптер GitLab в этой версии не проверен.»
5. Тег и Release на GitHub создаёт задача `publish`. Затем задача `mirror` отправляет тег в зеркало (`task mirror-push REF=refs/tags/vX.Y.Z`) и проверяет (`task mirror-verify TAG=vX.Y.Z`), что тег указывает на один SHA на обоих адресах.
6. Пайплайн тега в зеркале публикует каталог: задача `release-notes` готовит текст из CHANGELOG, `catalog-release` создаёт релиз GitLab для существующего тега.

Если после создания тега на GitHub что-то не удалось, ничего не откатывайте: тег на GitHub остаётся, а зеркало догоняют вручную.

- Не удался `dispatch` (запуск `ci.yml` на теге) — задача `mirror` пропущена: выполните `task mirror-push REF=refs/tags/vX.Y.Z` и `task mirror-verify TAG=vX.Y.Z` вручную (ключ — как в следующем пункте).
- Не удалась отправка или сверка тега (шаг 5): `GITLAB_MIRROR_SSH_KEY=… task mirror-push REF=refs/tags/vX.Y.Z`, затем `task mirror-verify TAG=vX.Y.Z`. Отправка повторяема. Ключ — закрытая часть ключа развёртывания; инструмент пишет его во временный файл с правами `0600` и удаляет.
- Не удалась задача каталога в зеркале (шаг 6): повторите задачу `catalog-release` (или весь пайплайн тега) в зеркале, когда тег уже там.

Зеркало только принимает: merge requests, issues и форки в нём выключены, `main` защищена, запись — ключом развёртывания. Пайплайны зеркала видны всем (Settings → CI/CD → General pipelines → Project-based pipeline visibility): `release-check` читает статус пайплайна без токена, при закрытых пайплайнах — HTTP 403. Запускают пайплайны только участники проекта. Ограничение GitLab: защита тегов не действует на владельца личного пространства.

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
task test-workflows  # internal/workflows: тест тонкости, контрактный тест адаптеров и статические проверки
task test-contract CI=github DIR=<каталог>  # сверка .ci-out/ фикстур с tests/ci-out.golden (задача contract)
task mirror-push REF=refs/heads/main        # отправка в зеркало; ключ — GITLAB_MIRROR_SSH_KEY
task mirror-verify TAG=vX.Y.Z               # тег на GitHub и в зеркале указывает на один SHA
task dist VERSION=vX.Y.Z                    # бинарники выпуска platform-ci в dist/ и проверка dist-check (нужен Go ровно DIST_GO_VERSION)
task dist-dry-run                           # путь вложений до выпуска: dist v0.0.0, dist-check, release-publish --dry-run --assets-dir dist
task release-assets VERSION=vX.Y.Z          # проверка опубликованного выпуска: вложения и побайтная пересборка dist (сеть)
```

- `task lint-ci` в CI и локально — одна и та же команда (actionlint — из `.platform-tools.yaml`, через `platform-ci tool`). zizmor выполняет онлайн-аудиты, только если задан `GH_TOKEN` (в CI задан всегда); локально: `GH_TOKEN=$(gh auth token) task lint-ci`.
- Фикстуры подключают `taskfiles/` локальным путём (`../../taskfiles/go.yml`), поэтому CI на ветке проверяет Taskfile и CLI этого же коммита, а не опубликованный тег. `ci.yml` вызывает workflows как `./.github/workflows/…` — тоже из этого коммита, в том числе `go-library.yml` для корневого модуля. `version-check` допускает локальный include только в самом `go-platform-ci`.
- Отрицательные проверки (`internal/fixtures`): сломанная копия фикстуры во временном git-репозитории должна дать падение — лишний `require` (`tidy-check`), испорченный и новый сгенерированный файл (`generate-check`), запрещённый импорт (`lint`, `arch-lint`), `null` в модуле платформы (`lint-config`), proto без пакета и удалённое поле (`proto-lint`, `proto-breaking`). Сверку версий `version-check` проверяют юнит-тесты `internal/versioncheck`.
- `internal/workflows` проверяет workflows. Тест тонкости: в `run:` reusable workflows и в `script`, `before_script` компонентов `templates/` одна строка без `if`, `case`, `for`, `while`, `jq`, `sed`, `awk`, `;`, `&&`, `||`, `$(`, обратных кавычек и `${{` — логика уходит в `platform-ci` и Taskfile; `go install`, `go run` пакетов (кроме `./internal/cmd/mirror` в корневом Taskfile) и `curl` чего-либо, кроме архива Task, в адаптерах запрещены; выражения в `if`, `outputs`, `with`, `env`, `strategy` — язык адаптера, `ci.yml` и `.gitlab-ci.yml` самого репозитория исключены; интерполяции `$[[ … ]]` в `script` запрещены (входы — через `variables:`). Кроме того: ключи `with:` есть среди входов вызываемого workflow, reusable workflows не вызывают соседей через `./` (только `$/`), в `concurrency` нет `github.job`, все задачи `ci.yml` перечислены в `needs` у `ci-ok`.
- Самопроверка адаптера GitLab — корневой `.gitlab-ci.yml`, выполняется только в зеркале: компоненты подключаются из того же коммита (`$CI_COMMIT_SHA`) на фикстуры `tests/`, задача `contract` сверяет `.ci-out/`. Образ `fixture-service` публикуется в реестр зеркала при каждом push в `main`, прошедшем фильтр `changes`, и при ручном прогоне — старые образы убирает политика очистки реестра (Settings → Packages and registries → Cleanup policies в проекте зеркала; порядок настройки — в [дизайне](docs/superpowers/specs/2026-12-19-ci-v0.4-gitlab-design.md), «Действия пользователя»).
- Тест `internal/fixtures` с тегом `integration` сверяет манифест с живыми выпусками (файл сумм каждой записи против `checksums_sha256`, имена вложений для четырёх платформ, `--version` бинарника платформы раннера) и гоняет ветку скачивания `ci-install` против `httptest`; фикстуры используют общий каталог инструментов `.bin/tools` репозитория.
- `dist` собирает с `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false` и закреплённым окружением сборки (`GOENV=off`, `GOWORK=off`, `GOFLAGS=`, `GOAMD64=v1`, `GOARM64=v8.0` и др.); сборка воспроизводима, `release-assets` на теге это проверяет (ADR 0006).
- Задача `dist-dry-run` в `ci.yml` (PR и `main`) проверяет путь вложений до выпуска без токена: `dist VERSION=v0.0.0` с `dist-check`, затем `release-publish --dry-run --assets-dir dist`. Раздел версии — во временном CHANGELOG, теги — из пустого временного репозитория: настоящие CHANGELOG и теги выпуск `v0.0.0` не пропустят. Готовность CHANGELOG проверяет `release-check` при выпуске.
- Новая задача в `ci.yml` добавляется в `needs` задачи `ci-ok` — это единственная обязательная проверка `main`.

## Лицензия

[MIT](LICENSE).
