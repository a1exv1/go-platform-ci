# 0002. Реализация v0.1: решения исполнителя, проверки на GitHub и замеры

Статус: принято · 2026-12-18

## Контекст

[Спецификация](../superpowers/specs/2026-12-18-ci-design.md) оставила исполнителю ряд решений: как закреплять actions, где держать версии Go, как переиспользовать проверки библиотеки в сервисе, как защитить теги выпуска, как снять вопрос доверия Task в CI. Часть ответов зависела от поведения GitHub и Task, которое нельзя проверить локально. Поэтому решения принимались в задачах плана, а проверялись на опубликованном репозитории: PR #1, запуски `50268487621` (первый) и `50269474987` (замеры ниже).

Источники:
- документация GitHub (`docs.github.com`) и changelog GitHub;
- исходники Task (`go-task/task`), документация Renovate;
- реальные запуски CI этого репозитория и ответы API GitHub при настройке.

## 1. Закрепление actions: SHA с тегом в комментарии

**Решение.** Каждый сторонний action закреплён полным SHA коммита, тег — в комментарии: `actions/checkout@3d3c42e5… # v7.0.1`. Lock-файла `.github/workflows/actions.lock` нет.

- Расширение `gh actions-lock`, которое генерирует lock-файл, недоступно в окружении разработки (ADR 0001, риск 7, — «не проверено на практике»). Ставить непроверенное расширение ради v0.1 не стали.
- Вызовы reusable workflows lock-файл всё равно не закрепляет (ADR 0001, раздел 2).
- Renovate (менеджер `github-actions`) извлекает и обновляет digest вместе с комментарием; извлечение проверено в `scripts/test/renovate.sh`.

Закреплённые actions v0.1.0:

| Action | Тег |
|---|---|
| `actions/checkout` | v7.0.1 |
| `actions/setup-go` | v7.1.0 |
| `actions/cache` | v6.1.0 |
| `actions/upload-artifact` | v7.0.2 |
| `actions/setup-node` | v7.2.0 |
| `astral-sh/setup-uv` | v10.4.2 |
| `go-task/setup-task` | v2.2.0 |
| `github/codeql-action/upload-sarif` | v4.39.7 |
| `docker/login-action` | v4.8.0 |

`setup-node` и `setup-uv` нет в ADR 0001: они нужны для `renovate-config-validator` (через `npx`) и zizmor (через `uvx`) в `task lint`. Версии сверены по GitHub Releases на 2026-12-18. У всех `actions/checkout` — `persist-credentials: false`.

**Пересмотреть**, когда `gh actions-lock` станет доступен: lock-файл закрепляет и транзитивные actions.

## 2. Версии Go и Renovate

**Решение.** Версии Go по умолчанию — переменные уровня workflow, каждая на своей строке с аннотацией Renovate:

```yaml
env:
  GO_OLDSTABLE: "1.26.12" # renovate: datasource=golang-version depName=golang
  GO_STABLE: "1.27.5" # renovate: datasource=golang-version depName=golang
```

Входы `go-versions` и `go-version` по умолчанию пустые. Задача `setup` (`permissions: {}`, без checkout) превращает их в выходы: матрицу `["1.26.12","1.27.5"]` и одиночную версию, а заданный вызывающим вход проверяет (непустой JSON-массив строк-версий).

Почему не так, как в плане:
- В плане значение по умолчанию — строка JSON во входе `go-versions` с `datasource=docker`. Regex-менеджер Renovate извлекает одно значение со строки с аннотацией, а JSON-массив — это две версии на одной строке.
- `env` недоступен в `strategy.matrix`, поэтому матрицу собирает задача `setup`.
- `datasource=golang-version` вместо `docker`: на него настроены правила Go в пресете `default`.

Политика Renovate для `golang-version`:
- патчи — одной группой `go toolchain`, с `separateMinorPatch: true`: по умолчанию Renovate кладёт патч в минорное обновление, и при выключенном миноре патчи не предлагались бы (проверено `renovate --dry-run=lookup`: 1.26.8 → 1.26.12 на ветке `renovate/patch-go-toolchain`, минор отфильтрован);
- минорные отключены: 1.26.x не должен уехать в 1.27, новую минорную версию Go добавляют руками (матрица N-1 и N);
- мажорные — через `dependencyDashboardApproval`, общим правилом для всех зависимостей, не только Go.

Цена: лишняя задача `setup` (~3–5 с) на каждый запуск. Семантика входов для вызывающих не изменилась.

## 3. Taskfile сервиса: два include вместо вложенного

**Решение.** `taskfiles/service.yml` содержит только задачи сервиса и не включает `go.yml`. Сервис подключает оба файла одной версии:

```yaml
includes:
  go: { taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=vX.Y.Z, flatten: true }
  service: { taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=vX.Y.Z, flatten: true }
```

Причина: при вложенном include Task вычисляет каталог задач вложенного файла относительно включающего (`GitNode.ResolveDir` в исходниках Task). Для git-адреса задачи `go.yml` запускались в родительском каталоге, для локального пути — в `taskfiles/`, а не в каталоге сервиса. Вариант «потребитель подключает оба файла» был заранее разрешён планом как запасной.

Цена: одна лишняя строка include в сервисе. `version-check` проверяет, что оба include указывают на один репозиторий и один `ref`. Шаблон сервиса должен содержать оба include.

## 4. `go-service.yml` переиспользует `go-library.yml` через `$/`

**Решение.** Задача `library` в `go-service.yml` вызывает соседний workflow так:

```yaml
library:
  uses: $/.github/workflows/go-library.yml
```

- Документация, Workflow syntax, [`jobs.<job_id>.uses`](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_iduses): `$/.github/workflows/{filename}` — рекомендуемый способ сослаться на reusable workflow в том же репозитории, и вызванный workflow берётся из того же коммита, что и вызывающий.
- Там же, про `steps[*].uses`: `$/` всегда разрешается относительно репозитория файла, в котором написан, а не вызвавшего репозитория.
- [Changelog 2026-07-30](https://github.blog/changelog/2026-07-30-reference-same-repository-actions-with-self-repository-syntax/): `$/` работает везде, где `./`, включая вызовы reusable workflows и вложенную композицию; нужен runner ≥ 2.336.0, только github.com.

Отклонено:
- `./.github/workflows/go-library.yml` — у потребителя разрешается относительно его рабочего пространства, а не `go-platform-ci` той же версии;
- `a1exv1/go-platform-ci/...@vX.Y.Z` — версия захардкожена и расходится с версией вызова до следующего обновления;
- дублирование задач — лишний код и риск расхождения.

Последствия:
- actionlint v1.7.12 не знает `$/` ([rhysd/actionlint#711](https://github.com/rhysd/actionlint/issues/711)). В `.github/actionlint.yaml` подавлено ровно это сообщение, и входы `library` actionlint не сверяет;
- поэтому `scripts/test/workflows_test.sh` сам проверяет, что ключи `with:` есть среди входов вызываемого workflow, и запрещает `uses: ./` в reusable workflows;
- там же запрещён `github.job` в `concurrency`: на уровне задачи этот контекст пуст. Группы concurrency содержат имя задачи строкой и суффикс `-platform-ci`, чтобы не совпасть с группой вызывающего workflow;
- служебный вход `artifact-prefix`: при двух вызовах в одном запуске (фикстуры библиотеки и сервиса) имена артефактов `junit-go<версия>` совпали бы.

Проверено на GitHub в PR #1: вложенный `library` выполняется из коммита PR, `version-check` внутри него работает.

## 5. Образ: ko, сборка и публикация — разные задачи

**Решение.**
- Образ собирает ko (`task image`), база `gcr.io/distroless/static-debian13:nonroot`, `CGO_ENABLED=0`, платформа `linux/amd64`.
- Сборка и публикация — две задачи с взаимоисключающими `if:`: `image` (`contents: read`, `PUSH=false`) и `image-publish` (`contents: read`, `packages: write`). Права задачи статичны, поэтому только так `packages: write` получает лишь та задача, которая публикует.
- `image-publish` ждёт `library`, `arch-lint` и `proto`: образ публикуется только после успешных проверок.
- Публикация — только `push` или `workflow_dispatch` по `main` или тегу `v*` и `publish: true`. PR, в том числе из форков, образ только собирают, без секретов и без `packages: write`. `workflow_dispatch` по тегу запускает `release.yml` (раздел 6): так публикуется образ `vX.Y.Z`.
- Вызывающая задача потребителя всё равно выдаёт `packages: write`: права во вложенной цепочке можно только сузить.
- Тег образа — версия сборки: имя тега или `<ветка>-<7 символов SHA>`, очищенные до `[A-Za-z0-9_.-]`. Та же версия уходит в ldflags.
- Метки OCI через `KO_ARGS`: `org.opencontainers.image.source`, `.revision`, `.version`. Метки `created` нет: ko собирает воспроизводимые образы со временем эпохи.
- Выход `image` — ссылка с digest без тега; шаг падает, если ko напечатал не `<repo>…@sha256:…`.

**Аттестация происхождения не сделана.** Актуальный `actions/attest` (обёртка `attest-build-provenance` v4) требует кроме `id-token: write` и `attestations: write` ещё `artifact-metadata: write`. Спецификация разрешала аттестацию только без лишних прав, поэтому она отложена.

## 6. Выпуск и защита тегов

**Решение.** Тег и GitHub Release создаёт только `release.yml` токеном `GITHUB_TOKEN`, после проверок (запуск на `main`, `main` не ушёл вперёд, CHANGELOG, теги, зелёный CI на коммите). Задача `publish` работает в окружении `release`, повторяет проверку тегов и CHANGELOG под `concurrency` и вызывает `gh release create` — релиз публикуется сразу, не черновиком.

Настройки `go-platform-ci` (2026-12-18, с согласия пользователя):
- ruleset «release tags: immutable» на `v*`: запрет обновления, удаления и non-fast-forward, без обхода;
- неизменяемые релизы включены;
- окружение `release`: развёртывание только с ветки `main`;
- ruleset «main»: только через PR, обязательная проверка `ci-ok`, без force push и удаления.

**Создание тегов `v*` не ограничено.** План требовал ruleset «создавать теги может только GitHub Actions». На репозитории личного аккаунта GitHub отклонил приложение GitHub Actions как актора обхода: `422 Actor GitHub Actions integration must be part of the ruleset source or owner organization`. Запрет создания без обхода заблокировал бы и сам выпуск.

Варианты (решение пользователя 2026-12-18 — **A**):
- **A (принят).** Создание не ограничивать. Правило «теги только через workflow `release`» записано в README. Изменить или удалить тег после создания нельзя: ruleset и неизменяемые релизы.
- **B (отложен).** Своё GitHub App с `contents: write` в списке обхода, токен — через `actions/create-github-app-token` из секрета окружения `release`. Это меняет интерфейс `release.yml` (секреты или входы для App) — ломающее изменение, и добавляет настройку в каждом репозитории.

Модель угроз: репозитории с одним владельцем, без соавторов с правом записи. Проверка «`main` и зелёный CI» защищает от ошибки, а не от злоумышленника с правом записи. Перед появлением соавторов вернуться к варианту B.

Детали:
- `--verify-tag` не нужен: `gh release create --target <SHA>` создаёт тег сам.
- Теги и SHA `main` читаются через API; ошибка API роняет шаг, а не даёт пустой список тегов.
- Дата выпуска — `date -u +%F` (UTC).
- `release-notes.sh` заканчивает раздел на следующем заголовке `## ` или на первой строке-ссылке `[x]: …`. Такая строка внутри раздела обрежет текст релиза (отмечено в README).
- После `gh release create` тег читается через API (аннотированный — разыменовывается) и сверяется с `$SHA`. Расхождение значит, что тег появился между проверкой и созданием Release, и Release повис на чужом теге: шаг падает с объяснением, дальше — вручную.
- `release-ci.yml` передаёт `dispatch-workflow: ci.yml`: выпуск самого `ci` запускает `ci.yml` на теге, и путь публикации образа по тегу проверяется на фикстуре сервиса (`ghcr.io/a1exv1/go-platform-ci/fixture-service:vX.Y.Z`).

**Запуск CI на теге выпуска.** События от `GITHUB_TOKEN` не создают новых запусков workflow, кроме `workflow_dispatch` и `repository_dispatch`:

> When you use the repository's `GITHUB_TOKEN` to perform tasks, events triggered by the `GITHUB_TOKEN` will not create a new workflow run, with the following exceptions:
>
> * `workflow_dispatch` and `repository_dispatch` events always create workflow runs.

([Triggering a workflow from a workflow](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow#triggering-a-workflow-from-a-workflow))

Тег, созданный `release.yml`, не запускает CI по `push: tags`. Поэтому у `release.yml` есть вход `dispatch-workflow`: после `gh release create` задача `publish` вызывает `gh workflow run <файл> --ref vX.Y.Z` (право `actions: write`). Сервис передаёт `dispatch-workflow: ci.yml`, в его `ci.yml` есть `on: workflow_dispatch`, а `go-service.yml` публикует образ и при `workflow_dispatch` по тегу `v*` — с версией `vX.Y.Z`, после всех проверок на теге. Если запуск не удался, выпуск уже сделан: шаг падает и печатает команду для ручного запуска.

Альтернативы: публиковать образ из самого `release.yml` (дублирует сборку и проверки `go-service.yml`) или токен GitHub App (вариант B, ломающее изменение). Цена выбранного варианта: вызывающая задача выпуска выдаёт `actions: write` всегда (права во вложенном вызове статичны и только сужаются), в том числе у библиотек, которым запуск не нужен.

## 7. Доверие Task в CI и закрепление `ref`

**Решение.**
- Workflows вызывают `task --trusted-hosts github.com …`, а не `task --yes`. Флаг есть в Task v3.55.0 и проверен на git-include с github.com. Доверие даётся только хосту, а не «да» на любой вопрос. Эталон golangci-lint `lint-config` качает `curl`'ом с `raw.githubusercontent.com`, Task этот хост не видит.
- `?ref=` в include — только тег или ветка, не SHA. Task клонирует ref с `depth=1`, и SHA не находится. Проверено в задаче 11 на опубликованном репозитории: `?ref=<ветка>` работает, `?ref=<sha>` — ошибка клонирования.
- `version-check` при вызове workflow по тегу сравнивает тег со строкой `?ref=` (поэтому `?ref=<sha>` при вызове по тегу — расхождение, код 1), а при вызове по SHA или ветке — SHA workflow с коммитом, на который указывает `ref` (`git ls-remote`).

## 8. Линтеры workflows: actionlint и zizmor

- **zizmor** ставится не action'ом, а `astral-sh/setup-uv` и вызывается `uvx zizmor@1.33.1 --min-severity medium .github/workflows` — той же командой `task lint` локально и в CI. `zizmorcore/zizmor-action` не взят, чтобы команда была одна.
  - Онлайн-аудиты (подмена коммитов, уязвимые версии actions) zizmor выполняет только с `GH_TOKEN`. В CI он задан (`github.token`, `contents: read`), локально — по желанию: `GH_TOKEN=$(gh auth token) task lint`. Без токена локальный прогон слабее CI — это осознанное расхождение.
- **actionlint** запускается с `-shellcheck= -pyflakes=`: на раннере shellcheck есть, на машине разработчика — не всегда, а `task lint` должен давать одинаковый результат. Цена — скрипты в `run:` shellcheck не проверяет.
- Подавления в `.github/actionlint.yaml` узкие: свойства `job.workflow_ref/sha/repository` (есть в документации GitHub, actionlint v1.7.12 их не знает) и вызов через `$/` (раздел 4).

## 9. Прочие решения

- **`proto-breaking` без базы.** Если в целевой ветке PR в каталоге модуля нет `.proto`, сравнивать не с чем: шаг пишет `::notice` и завершается успешно. Найдено в первом запуске на GitHub (`main` без фикстур), исправлено в `373c988`. Для сравнения в PR делается checkout с `fetch-depth: 0`, `BUF_AGAINST=<корень>.git#branch=origin/<база>[,subdir=<каталог>]`.
- **`ci-ok` — единственная обязательная проверка `main`.** Имена задач вложенных вызовов зависят от матрицы Go и меняются при обновлении. `ci-ok` (`if: always()`) ждёт все задачи `ci.yml` и падает, если хоть одна не `success` и не `skipped`. Что все задачи перечислены в `needs`, проверяет `workflows_test.sh`.
- **Пресеты Renovate** лежат в `renovate/`, поэтому подключение — `github>a1exv1/go-platform-ci//renovate/<имя>#vX.Y.Z`, а не `:<имя>`, как в спецификации. Между пресетами — относительные ссылки `./default`: тег наследуется от ссылающегося пресета. Собственный `renovate.json` этого репозитория использует `local>…//renovate/default` без тега.
- **Нет группы `dev tools` и правила для `tools/go.mod`** (спецификация, «Пресеты Renovate», `default` и `library`). Инструменты живут в Taskfile `ci` (`go run <пакет>@<версия>`), у потребителей `tools/go.mod` нет, группировать нечего. Версии инструментов обновляются отдельными PR в самом `ci`.
- **`main-package`** по умолчанию — единственный каталог в `./cmd/`; `.platform.yaml` не читается. Иначе — ошибка с подсказкой.
- **SARIF** не загружается в PR из форка (токен только на чтение); категория для подкаталога — `golangci-lint/<каталог>`.
- **Ввод в `run:`** — только через `env:`. Сообщения `::error` не печатают значения входов: перевод строки во входе мог бы внедрить команду workflow.

## 10. Замеры времени и кеши

Запуск [`50269474987`](https://github.com/a1exv1/go-platform-ci/actions/runs/50269474987) на PR #1, 2026-12-18, `ubuntu-24.04`. Время от начала до конца — **4 мин 16 с**; кеши тёплые.

| Задача | Время |
|---|---|
| `fixtures` (`task test-fixtures`: taskfiles на фикстурах, интеграционный тест, образы ko, отрицательные случаи) | 253 с |
| `fixture-service / image` | 93 с |
| `scripts` (`task test-scripts`) | 87 с |
| `fixture-library / integration` | 83 с |
| `fixture-service / proto` | 81 с |
| `lint` (`task lint`) | 53 с |
| `fixture-library / lint` | 48 с |
| `fixture-service / arch-lint` | 46 с |
| `fixture-service / library / test (go 1.27.5)` | 41 с |
| `fixture-library / test (go 1.27.5)` | 39 с |
| `fixture-library / vuln` | 32 с |
| `fixture-service / library / vuln` | 30 с |
| `fixture-service / library / lint` | 29 с |
| `fixture-service / library / test (go 1.26.12)` | 19 с |
| `fixture-library / generate` | 18 с |
| `fixture-library / test (go 1.26.12)` | 17 с |
| `fixture-service / library / generate` | 17 с |
| `fixture-library / tidy` | 15 с |
| `fixture-service / library / tidy` | 13 с |
| `fixture-library / version-check` | 10 с |
| `fixture-upgrade / upgrade` | 9 с |
| `fixture-service / library / version-check` | 6 с |
| `fixture-service / library / integration` (тестов нет, пропуск) | 5 с |
| `setup` (обе фикстуры и вложенный) | 3–5 с |
| `fixture-service / image-publish` (в PR пропускается) | 0 с |

Задачи потребителя идут параллельно, поэтому время одного вызова `go-library.yml` определяет самая долгая задача — `integration` или `lint` (до ~1,5 мин). Критический путь `ci.yml` — `fixtures`: он последовательно гоняет все taskfiles, включая сборку двух образов и контейнер testcontainers.

Кеши:
- `actions/setup-go` со встроенным кешем (`GOMODCACHE` и `GOCACHE`), `cache-dependency-path: "**/go.sum"`. Ключ — ОС, версия Go и хеш всех `go.sum`. В запуске все задачи восстановили кеш по основному ключу (`Cache hit`). Собранные `go run <пакет>@<версия>` инструменты лежат в `GOCACHE` и тоже переиспользуются. Ключ общий для всех задач одной версии Go: сохраняет его первая задача, которая не попала в кеш, поэтому содержимое зависит от того, какая задача была первой.
- `actions/cache` для `GOLANGCI_LINT_CACHE` в `runner.temp`, ключ — ОС, версия golangci-lint и хеш `go.sum`, с `restore-keys` по версии.
- Задачи `lint` и `scripts` самого `ci` идут с `cache: false` у `setup-go` и `enable-cache: false` у `setup-uv`: им нужны только `go run` нескольких утилит.
- Изоляция: кеши GitHub разделены по ветке; PR читает кеш своей ветки и базовой, но не пишет в кеш `main`. Отравить кеш `main` из PR, в том числе из форка, нельзя.

## Не сделано и открытые вопросы

1. **Аттестация происхождения образа** — нужен `artifact-metadata: write` (раздел 5).
2. **Образ с тегом версии** публикуется запуском CI на теге через `dispatch-workflow` (раздел 6). На реальном выпуске сервиса ещё не проверен: первый такой выпуск — у шаблона.
3. **`KO_BASE_IMAGE` закреплён только тегом** `nonroot`. Renovate не обновит такой тег; закрепление digest отложено.
4. **Renovate после установки приложения Mend:** проверить реальную группировку (`go-platform-ci` одним PR из трёх менеджеров, `go toolchain`, `golangci-lint`) и что `vulnerabilityAlerts` в `library` работают при выключенном `go.mod`. До установки проверено только статически (`renovate-config-validator`, `renovate.sh`).
5. **Публикация фикстуры в `ghcr.io`** произойдёт при первом push в `main`; видимость пакета и привязку к репозиторию проверить тогда.
6. **`tools-update`** из списка задач спецификации не сделан: общий Taskfile не ведёт `tools/go.mod` потребителя.
7. **Локальная разработка:** на OrbStack testcontainers и ko нужен `DOCKER_HOST` (README); контейнер ryuk testcontainers остаётся после прогона — штатное поведение.
8. **Защита создания тегов** — только правилом (раздел 6, вариант A).

## Последствия

- README фиксирует примеры подключения, таблицы задач и входов — это публичный контракт v0.1.0.
- Шаблон сервиса (`go-platform-template`) должен подключать оба Taskfile (`go.yml` и `service.yml`) и выдавать `packages: write` вызову `go-service.yml`.
- Соглашения платформы и ADR `core` нужно обновить: пресет `//renovate/<имя>`, `?ref=` только тегом, правило «теги только через workflow `release`».
