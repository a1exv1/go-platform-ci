# 0001. Хостинг и проверенный стек: публичный GitHub, GitHub Actions, инструменты, Renovate, Taskfile

Статус: принято · 2026-12-17

## Контекст

Соглашения требуют сверять возможности и версии с первоисточником, а не с памятью. Перед дизайном `ci` проверено всё, на чём он будет стоять. Источники:
- документация GitHub (`github/docs`, ветка `main`);
- исходники документации и кода GitLab (`gitlab-org/gitlab`);
- REST/GraphQL API gitlab.com и GitHub (только чтение);
- Go module proxy, GitHub Releases, Docker Hub, gcr.io;
- документация и исходники golangci-lint, Renovate, Task, testcontainers-go, go-arch-lint.

Задание на `ci` и соглашения писались под приватную группу `gitlab.com/platform-go`. Проверка показала, что на тарифе Free этот путь упирается в квоту CI (раздел 1). Пользователь решил перенести платформу на публичный GitHub.

## 1. Решение о хостинге

**Платформа переезжает в публичные репозитории на GitHub. CI работает на стандартных раннерах GitHub.**

| | gitlab.com Free (приватная группа, текущее состояние) | GitHub, публичные репозитории |
|---|---|---|
| Минуты CI | 400 в месяц на группу; к 2026-12-17 израсходовано 129, пайплайн `core` ≈ 5,5 мин | стандартные раннеры бесплатны и без лимита |
| Раннер | `small`: 2 vCPU, 8 GB | `ubuntu-latest`: 4 vCPU, 16 GB, одноразовая VM |
| Публичные проекты | тоже тратят минуты; скидка 0.5 — только в программе GitLab for Open Source | — |
| Доступ к модулям платформы | приватный: `GOPRIVATE`, `.netrc` с `CI_JOB_TOKEN`, allowlist job token, участие запускающего в проекте-библиотеке, токен в Docker-сборке | публичный: `proxy.golang.org`, никаких токенов |
| Renovate | свой runner в CI (тратит минуты); токены группы и проекта на gitlab.com — только Premium | приложение Mend Renovate для GitHub |

**Отклонено:**
- **Свой раннер на домашнем NAS (Celeron J4125, 10 GB).** Для публичных репозиториев GitHub прямо не рекомендует self-hosted раннеры: pull request из форка может выполнить код на машине. Для приватного GitLab NAS снимает квоту, но работает медленнее облачных раннеров, требует `privileged` Docker на машине с личными данными и не убирает сложность приватных модулей.
- **Платный тариф.** Постоянная плата за личный проект, который может быть открытым.

**Последствия, которые выходят за пределы этого репозитория** (каждое — только с согласия пользователя):
- **Пути (решение пользователя 2026-12-17):** репозитории лежат в личном аккаунте и называются с префиксом: `github.com/a1exv1/go-platform-core`, `-pg`, `-httpserver`, `-template`, `-ci`, позже `-new` и `-charts`. У GitHub нет вложенных групп, поэтому общий префикс заменяет группу GitLab. Свой домен (vanity-путь) и отдельную организацию не используем. Если появятся соавторы, репозитории можно передать в организацию до `v1.0.0`.
- путь модуля `core` меняется с `gitlab.com/platform-go/core` на `github.com/a1exv1/go-platform-core`; нужен перевыпуск (`v0.2.0` с записью в CHANGELOG);
- CI `core` переносится на GitHub Actions;
- разделы соглашений «Модули и версии» (приватные модули), «Инструменты, линтер, CI» и «Renovate» правятся в оригинале в `template`; ADR 0005 `core` частично устаревает;
- лицензия во всех репозиториях — MIT (решение пользователя 2026-12-18);

## 2. GitHub Actions: переиспользование CI

- **Reusable workflows** (`on: workflow_call`, вызов `jobs.<id>.uses: owner/repo/.github/workflows/<файл>.yml@<ref>`):
  - типы входов — только `string`, `number`, `boolean`; массивов нет;
  - в вызывающей задаче доступны только `name`, `uses`, `with`, `secrets` (`inherit`), `strategy`, `needs`, `if`, `concurrency`, `permissions`;
  - до 10 уровней вложенности и до 50 уникальных reusable workflows на файл;
  - переменные `env` вызывающего workflow в вызванный не передаются;
  - права `GITHUB_TOKEN` вызванный workflow может только понизить;
  - раннеры и оплата — по контексту вызывающего репозитория.
- **Своя версия внутри вызванного workflow:** `job.workflow_repository`, `job.workflow_sha` и `job.workflow_ref`. С ними workflow может сделать checkout собственного репозитория той же версии, например чтобы взять скрипты или эталонный конфиг линтера. В документации есть готовый пример. Решает проблему «шаблон не знает своей версии».
- **Composite actions** (`action.yml`) — шаги внутри задачи вызывающего репозитория, мельче reusable workflow.
- **Закрепление версий.**
  - GitHub рекомендует закреплять сторонние actions полным SHA.
  - Новый механизм — **lock-файл зависимостей workflow** `.github/workflows/actions.lock`. Его генерирует расширение `gh actions-lock`, он закрепляет actions вместе с транзитивными и проверяет идентичность репозитория. Он **не закрепляет вызовы reusable workflows** (`jobs.<id>.uses`), их нужно закреплять SHA.
  - Renovate читает и обновляет `actions.lock`.
- **Неизменяемые релизы** (immutable releases): тег, привязанный к релизу GitHub, нельзя передвинуть.
- **Безопасность.** `pull_request_target` и `workflow_run` с checkout кода из PR опасны: общий кеш с основной веткой, права на запись и секреты. Права `GITHUB_TOKEN` задаются минимальными явно.

## 3. Отчёты в GitHub

- **Code scanning** для публичных репозиториев бесплатен. golangci-lint v2 умеет `--output.sarif.path`, файл загружается через `github/codeql-action/upload-sarif` (бандл CodeQL v2.27.7, 2026-12-14). Это аналог Code Quality GitLab: находки видны в PR и на вкладке Security. Ещё есть аннотации в diff от `golangci/golangci-lint-action` v9.3.0.
- **JUnit.** Встроенного отчёта о тестах, как в GitLab, у GitHub нет. Варианты:
  - сводка задачи (`$GITHUB_STEP_SUMMARY`);
  - сторонние actions `dorny/test-reporter` v3.3.1 или `mikepenz/action-junit-report` v6.7.1;
  - gotestsum сам пишет JUnit.
- **Покрытие.** Встроенного виджета нет. Варианты: процент в сводке задачи (`go tool cover -func`) или внешний сервис (`codecov/codecov-action` v7.1.1; условия Codecov для открытых проектов не проверялись).

## 4. Раннеры, Docker, сборка и публикация образов

- **`ubuntu-24.04`** (образ 20261129.29.1): Docker Server 28.0.4, Buildx 0.39.1, Compose 2.38.2 установлены.
  - testcontainers-go v0.45.0 работает с локальным Docker раннера напрямую, без DinD и без `privileged`.
  - Для GitHub-hosted раннеров вопроса «kaniko или BuildKit rootless» нет: `docker/setup-buildx-action` и `docker/build-push-action` собирают образ на VM.
- **Сборка образов:** `docker/build-push-action` v7.4.0, `setup-buildx-action` v4.4.1, `login-action` v4.8.0, `metadata-action` v6.2.0.
- **Происхождение сборки:** `actions/attest-build-provenance` v4.2.2.
- **GitHub Container Registry** (`ghcr.io`):
  - вход по `GITHUB_TOKEN` с `packages: write`;
  - образ привязывается к репозиторию, если публикуется из его workflow, или по метке `org.opencontainers.image.source`.

  Бесплатность хранения и трафика для публичных пакетов **не проверена** по странице биллинга.
- **distroless:** у `gcr.io/distroless/static-debian13` есть тег `nonroot`.
- **Справочно (на GitHub не используется):** kaniko заархивирован; GitLab документирует BuildKit rootless (`moby/buildkit` v0.35.2) как замену; Buildah — v1.46.1.

## 5. golangci-lint v2

- Последняя версия — **v2.16.0** (2026-12-09).
- **Наследования конфигурации или удалённой базы нет.** В `.golangci.reference.yml` нет `include` и `extends`. Запрос на общие пресеты (#1141) открыт, а предложение о композиции через `include` (#6621) закрыто без реализации.
- Конфиг ищется в текущем каталоге, затем вверх по дереву, затем в домашнем каталоге. Явно задаётся флагом `-c`. Проверка по JSON Schema — `golangci-lint config verify`.
- **Форматы вывода:** `sarif`, `code-climate`, `junit-xml`, `checkstyle`.
- Общую часть раздаём своим механизмом, выбор — в дизайне.

## 6. Renovate

- Последняя версия — **45.40.1** (2026-12-17).
- **На GitHub** — приложение Mend Renovate (`github.com/apps/renovate`), ставится на организацию: все репозитории или выбранные. Условия бесплатного использования для публичных репозиториев не перепроверялись. Альтернатива — `renovatebot/github-action` v48.0.3.
- **Общий пресет:** `"extends": ["github>a1exv1/go-platform-ci"]` читает `default.json`. Можно указать тег (`#v0.1.0`) и имя пресета (`:library` → `library.json`).
- **Менеджер `github-actions`:**
  - обновляет actions (`depType: action`) и вызовы reusable workflows (`depType: workflow`) — по отдельности;
  - теги вида `v1`, `v1.2`, `v1.2.3`;
  - закрепление SHA с тегом в комментарии (`helpers:pinGitHubActionDigests`);
  - поддерживает `actions.lock`.
- Версии вне стандартных файлов (матрица Go во входах workflow; до v0.5 — и переменные версий инструментов вроде `GOLANGCI_LINT_VERSION`) обновляет regex в `customManagers`, как в `core`. С v0.5 версии инструментов — в манифесте `toolset/manifest.yaml` и `.platform-tools.yaml`, их обновляет отдельный менеджер (ADR 0006).

## 7. Taskfile: удалённые Taskfile

- **Стабильны.** Вышли из эксперимента и включены по умолчанию с **Task v3.53.0** (анонс 2026-08-18). Текущая версия — v3.55.0.
- **Источники:**
  - HTTP(S), например `https://raw.githubusercontent.com/...`;
  - Git по HTTPS (`https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0`);
  - Git по SSH.
- **Безопасность:**
  - при первом запуске Task спрашивает, доверять ли файлу; при отказе выход с кодом 104;
  - при каждом изменении файла спрашивает снова;
  - в CI вопросы снимаются флагами `--yes` и `--trusted-hosts` (или `remote.trusted-hosts` в taskrc);
  - можно закрепить `checksum:`.
- **Кеш:** `--offline`, `--clear-cache`.
- **Установка в CI:** `go-task/setup-task` v2.2.0 (на GitHub сборка `task` из исходников, ~110 с в CI `core`, не нужна).
- **Не проверено:** как Renovate обновит `?ref=` в `includes` Taskfile. Вероятно, нужен regex в `customManagers`.
- **Проекты на GitLab:** проверки gitlab.com (Renovate на Free, менеджер `gitlabci`, компоненты) — в [ADR 0005](0005-gitlab-adapter.md).

## 8. Версии на 2026-12-17

| Инструмент или action | Версия | Дата | Примечание |
|---|---|---|---|
| Go | 1.27.5 и 1.26.12 | — | N и N-1; `actions/setup-go` v7.1.0 |
| golangci-lint | v2.16.0 | 2026-12-09 | `golangci/golangci-lint-action` v9.3.0 |
| gotestsum | v1.13.0 | 2025-09-11 | последний релиз, репозиторий жив |
| govulncheck | v1.11.0 | 2026-12-10 | `golang/govulncheck-action` v1.1.0 |
| gocover-cobertura | v1.6.0 | 2026-12-14 | на GitHub Cobertura, возможно, не нужен |
| go-arch-lint | v1.19.3 | 2026-11-28 | конфиг `version: 3`, `go 1.26.0` |
| buf | v1.76.0 | 2026-12-03 | `go 1.26.7`; `bufbuild/buf-action` v1.7.0 |
| Task | v3.55.0 | 2026-12-01 | `go-task/setup-task` v2.2.0 |
| testcontainers-go | v0.45.0 | 2026-11-05 | |
| actions/checkout | v7.0.1 | 2026-07-20 | |
| actions/cache | v6.1.0 | 2026-06-26 | |
| actions/upload-artifact | v7.0.2 | 2026-10-07 | |
| docker/build-push-action | v7.4.0 | 2026-09-15 | |
| Renovate | 45.40.1 | 2026-12-17 | |
| actionlint | v1.7.12 | 2026-03-30 | линтер workflow |
| zizmor | v1.33.1 | 2026-11-22 | аудит безопасности workflow |

## 9. Выводы по GitLab (для истории)

На случай возврата к GitLab — что проверено 2026-12-17 на GitLab 19.8:
- CI/CD Components и Catalog — GA, доступны на Free.
- Теги `vX.Y.Z` принимаются как версии.
- Частичные версии работают только после публикации в каталоге.
- `rules:exists` в задаче компонента ищет файлы у потребителя.
- Code Quality, JUnit и Cobertura доступны на Free.
- Allowlist `CI_JOB_TOKEN` пуст у `core` и `ci`.
- Токены группы и проекта на gitlab.com требуют Premium.
- Hosted runners называются `k8s.saas-linux-*`, а документация описывает docker+machine.
- Задача `integration` в `core` без `--tls=false`, `docker:dind` не закреплён.

## Риски

1. **Переезд `core` и смена пути модуля.** Пока потребителей нет, это дёшево. Путь привязан к GitHub и к личному аккаунту: передача в организацию или смена хостинга снова поменяет пути у всех потребителей. Принято сознательно (vanity-путь отклонён).
2. **`proxy.golang.org` кеширует версии навсегда.** Тег, который однажды скачали через прокси, нельзя заменить, только отозвать директивой `retract`. Проверка релиза (CHANGELOG, тег на коммите из `main`) должна выполняться **до** того, как тег станет публичным, или принимается, что ошибочную версию отзывают.
3. **Публичный код.** Личное и данные работодателя не должны попасть в историю. Правила есть, но цена ошибки выше: история и форки остаются публичными. Перед первым публичным push нужно проверить всю историю, а не только diff.
4. **Безопасность workflow в публичном репозитории.** PR из форков; не использовать `pull_request_target` с checkout кода PR; минимальные `permissions`; закреплённые actions (`actions.lock` или SHA). Включить проверку workflow в CI: actionlint и zizmor.
5. **Нет встроенных отчётов о тестах и покрытии.** Нужны сторонние actions или сводка задачи — это зависимость от сторонних авторов.
6. **golangci-lint не умеет наследовать конфиг.** Механизм выбирается в дизайне.
7. **Не проверено:** условия Mend Renovate и GHCR для публичных репозиториев по страницам биллинга; работа `gh actions-lock` на практике.
