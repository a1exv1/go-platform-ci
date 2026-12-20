# Changelog

Формат — [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), версии — [SemVer](https://semver.org/lang/ru/).

## [Unreleased]

## [0.8.1] - 2026-12-21

PR обновлений и уязвимостей приходят сразу зелёными и в библиотеках с `examples/`. Решения — в ADR 0010.

### Исправлено

- Пресет `default`: `postUpdateOptions: ["gomodTidyAll"]` вместо `gomodTidy`. PR Renovate прибирает и модули с локальным `replace` на обновлённый модуль (`examples/` библиотеки): `examples/go.sum` и косвенные строки `examples/go.mod` приходят в том же PR, CI сразу зелёный. Раньше PR оставлял `examples` неприбранным, и `tidy` с `integration` в `examples` падали (`pg` #4, PR Dependabot в `ci`). Проверено Renovate CLI на фикстуре `ci` и на `pg` (ADR 0010).

### Изменено

- `renovate.json` самого `ci`: фикстуры `tests/` видны Renovate. Обычные обновления в них выключены, PR об уязвимостях поднимаются (`vulnerabilityAlerts.enabled: true`). `**/testdata/**` по-прежнему исключён.
- README, раздел «Пресеты Renovate»: PR открывает только Renovate. `dependabot.yml` не создавать, Dependabot security updates выключены, оповещения Dependabot включены.
- ADR 0010. README: примеры закреплены на v0.8.1.

## [0.8.0] - 2026-12-20

Приватная библиотека или сервис проходят CI без настроек, свои приватные модули подключаются входом и секретом, скачивание инструментов видно. Решения — в ADR 0009.

### Добавлено

- Подкоманда `platform-ci repo-visibility` и задача `repo-visibility`: видимость репозитория в `.ci-out/repo-visibility.env` (`PLATFORM_CI_REPO_VISIBILITY`: `public`, `private`, `internal`, `unknown`). Источник — событие GitHub или `CI_PROJECT_VISIBILITY`, без них — API хостинга; ошибка — `unknown` с предупреждением.
- Подкоманда `platform-ci lint-report`: сводка `.ci-out/summary/lint.md` по отчёту Code Climate; `--annotations N` — первые N замечаний аннотациями GitHub, остальные — строкой «ещё M». Задача `lint` пишет сводку всегда (и при замечаниях), переменная `LINT_ANNOTATIONS` (по умолчанию 0).
- Вход `go-private` (`GOPRIVATE`) и необязательный секрет `go-private-token` у `go-library.yml`, `go-service.yml` и `release.yml`; вход `go-private` у компонентов GitLab (токен — `PLATFORM_CI_GO_PRIVATE_TOKEN`, без него — `CI_JOB_TOKEN`). git получает токен от помощника учётных данных только для сервера хостинга; токена нет в argv, URL, логах и `.gitconfig`.
- Прогресс скачивания в stderr у `platform-ci tool install`, `tool run` (первая установка) и `ci-install`: в терминале — полоса в одну строку и итог на её месте («<инструмент> vX.Y.Z — скачан и проверен, N МБ, T с»), не в терминале (CI, `NO_COLOR`) — строка начала и строка итога; перед сборкой из исходников — строка «собираю … из исходников, это займёт минуты».
- ADR 0009. README: раздел «Приватный репозиторий»; примеры закреплены на v0.8.0.

### Изменено

- `go-library.yml`, задача `lint`: SARIF загружается в code scanning только в публичном репозитории. В непубличном — шаг-пропуск со строкой в логе и сводке. Сводка `summary/lint.md` — в сводке задачи всегда.
- `go-library.yml`, задача `lint`: аннотации замечаний даёт `lint-report` (первые 10, заголовок — линтер, сверх лимита — строка «ещё M») во всех репозиториях; problem matcher `go` из `setup-go` в этой задаче снимается. Раньше аннотации давал он по текстовому выводу golangci-lint. Раньше `lint` в приватном репозитории падал на загрузке SARIF (`Resource not accessible by integration`).
- `release-check`: в непубличном репозитории проверка `proxy.golang.org` пропускается сама (путь модуля наружу не отправляется); видимость не определилась — отказ. Вход `proxy-check` прежний.
- `release-check`, `release-publish`, `platform-upgrade`: пара `GIT_CONFIG_*` с токеном для git дописывается после пар окружения, а не затирает их.
- Строки `platform-ci tool` и `ci-install` об установке: «скачан и проверен» с размером и временем вместо платформы в конце; `ci-install-service` пишет свои строки со своим префиксом.

## [0.7.0] - 2026-12-20

Сервис без proto проходит общий CI. Задача `generate` стала общей. У `lint-config`, `tool` и go-arch-lint два источника настроек: файл платформы (его пишет генератор шаблона) и файл автора сервиса поверх него. Решения — в ADR 0008.

### Добавлено

- Подкоманда `platform-ci proto-lint`: `buf lint`. Нет ни одного `.proto` (отслеживаемого или нового неигнорируемого) и нет `buf.yaml` — пропуск со строкой `proto-lint: нет .proto и buf.yaml — сервис без proto, проверка пропущена` (на GitHub ещё `::notice`). `buf.yaml` без `.proto` — ошибка конфигурации с подсказкой.
- Задача `generate` в `go.yml`: обёртки `tool shims` первыми в `PATH` и `go generate ./...`. `generate-check` вызывает её.
- `lint-config`: необязательный файл платформы `.golangci.platform.yml` (флаг `-platform`) между эталоном и `.golangci.local.yml`. Правила depguard в нём — только `platform-*`, правила эталона он только отключает через `null`. У автора префикс `platform-` занят. Одно имя правила в двух файлах — ошибка с обоими файлами.
- `tool`: необязательный файл платформы `.platform-tools.platform.yaml` (флаг `--platform-overlay`), читается перед `.platform-tools.yaml`. Запись автора с тем же `name` перекрывает запись платформы. `tool list` показывает источник `платформа`. Обёртки `tool shims` и `vuln` для `tools/` передают оба файла.
- Подкоманда `platform-ci arch-config`: собирает `.go-arch-lint.yml` из `.go-arch-lint.platform.yml` и необязательного `.go-arch-lint.local.yml`. Словари сливаются вглубь, списки дописываются. Имена в `components` и `vendors` автора не совпадают с именами платформы, `version` задаёт только платформа. `null` и пустые значения в обоих файлах — ошибка. Без файла платформы подкоманда ничего не делает, но собранный ею `.go-arch-lint.yml` без файла платформы — ошибка (устаревшие правила). Свой `.go-arch-lint.yml` без заголовка `arch-config` не перезаписывается.
- Фикстура `tests/go-service-noproto` (без proto, с файлами платформы и автора) и задача `fixture-service-noproto` в `ci.yml`: весь `go-service.yml`.
- Срок интеграционных тестов: переменная Taskfile `TEST_INTEGRATION_TIMEOUT` (`go test -timeout`, по умолчанию `10m`) и вход `integration-timeout-minutes` (по умолчанию 10) в `go-library.yml`, `go-service.yml` и компонентах GitLab. На GitLab срок задачи `integration` — вход плюс 15 минут.
- ADR 0008. README: раздел «Два источника настроек: платформа и автор», обязательные файлы сервиса, ограничение Task 3.55 для параллельных `task` с git-include (go-task/task#3011).

### Изменено

- `arch-lint` сначала вызывает `platform-ci arch-config`. Сервису без `.go-arch-lint.platform.yml` это ничего не меняет.
- `proto-lint` вызывает `platform-ci proto-lint` вместо `tool run buf -- lint`. Для сервиса с `.proto` поведение прежнее.
- Пресет `default`: пары версия + сумма читаются и из `.platform-tools.platform.yaml`.
- Эталон `.gitignore`: строка `.go-arch-lint.yml` (результат `arch-config`). Отслеживаемый `.go-arch-lint.yml` сервиса без генератора она не скрывает.
- Слияние YAML `lint-config` вынесено в общий пакет `internal/yamlmerge` (его использует и `arch-config`). Поведение прежнее.
- Заголовок `.golangci.yml` называет только прочитанные файлы слоёв.
- README: `buf.yaml` — файл сервиса с proto, а не обязательный; примеры закреплены на v0.7.0.

### Изменено (ломающее)

- Задача `generate` в `go.yml`. Своя задача `generate` в `Taskfile.yml` рядом с include `flatten: true` теперь даёт ошибку Task `Found multiple tasks (generate) included by "go"` на любой задаче.

### Что сделать руками

- `httpserver/examples`, `connect/examples` и другие модули со своей задачей `generate` в `Taskfile.yml`: в том же PR, где `?ref=` поднимается до v0.7.0, удалить свою задачу `generate` — общая делает то же (`tool shims` и `go generate ./...`). Если своя задача делает больше, оставить её и добавить в include `go` строку `excludes: [generate]`: тогда `generate-check` вызовет её. Без одного из двух шагов Task падает на любой задаче.
- `.gitignore` всех репозиториев платформы и проектов на ней: добавить `.go-arch-lint.yml` после `.golangci.yml` (эталон — README, раздел «`.gitignore`»). Сервису без генератора с отслеживаемым `.go-arch-lint.yml` строка не мешает.
- Сервис без proto: удалить `buf.yaml`, если `.proto` нет, иначе `proto-lint` упадёт с ошибкой конфигурации.
- Шаблон (генератор): писать файлы платформы `.golangci.platform.yml` (правила `platform-*`), `.platform-tools.platform.yaml` и `.go-arch-lint.platform.yml` вместо общих файлов, а `.go-arch-lint.yml` не коммитить. Файлы автора `.golangci.local.yml`, `.platform-tools.yaml` и `.go-arch-lint.local.yml` генератор не перезаписывает.

## [0.6.0] - 2026-12-20

Находки потребителей v0.5.0. Renovate читает модули `examples/` и больше не выдаёт ошибок в панели. Линтер проверяет интеграционные тесты и запрещает `DefaultServeMux`. `generate-check` видит инструменты манифеста. `release-check` ждёт CI на коммите. Решения — в ADR 0007.

### Добавлено

- Фикстура библиотеки с модулем `examples/` (`tests/go-library/examples`: свой `go.mod` с `replace ../` и свой `Taskfile.yml`) и задача `fixture-examples` в `ci.yml` — второй вызов `go-library.yml`, как у библиотек с примерами.
- ADR 0007: находки потребителей v0.6.
- Подкоманда `platform-ci tool shims --out <каталог>`: обёртки `<имя> → tool run <имя>` для инструментов манифеста (с дополнением).
- `release-check --ci-wait` (по умолчанию 10m): незавершённые запуски `--ci-workflow` проверка ждёт, опрашивая статус каждые 20 с; 0 — без ожидания.

### Изменено

- `.gitignore`: единый эталон для всех репозиториев платформы и проектов на ней (README, раздел «`.gitignore`»); `.gitignore` репозитория `ci` приведён к нему.
- Пресеты Renovate: Renovate теперь читает каталоги `examples/` (`go.mod`, `Taskfile.yml`, Dockerfile, workflows). Раньше `config:recommended` исключал их через `:ignoreModulesAndTests`. `ignorePaths` в `default` — тот же список без `**/examples/**`. У потребителей возможны новые PR.
- Пресет `default`: `?ref=` ci обновляется в любом `Taskfile.yml` (в том числе `examples/Taskfile.yml`) одним PR с корнем.
- Пресет `library`: не обновляется ни один `go.mod` (`**/go.mod`, раньше — только корень). PR `[SECURITY]` поднимает уязвимую зависимость в корне и в `examples/go.mod` одной веткой, `go mod tidy` выполняется в обоих модулях.
- Пресет `default`: пакеты `a1exv1/go-platform-*` (теги `ci`, компоненты GitLab, Go-модули платформы) — без задержки `minimumReleaseAge`, остальные зависимости — по-прежнему 3 дня.
- Пресет `default`: `semanticCommits: "enabled"` — заголовки PR `chore(deps): …` и в репозитории с короткой историей.
- `tidy-check` при расхождении пишет «выполните `go mod tidy` в <каталог> и закоммитьте go.mod и go.sum» (каталог модуля от корня репозитория).
- Workflows `ci` идут на `ubuntu-26.04` (было `ubuntu-24.04`); итоговая задача `ci-ok` — на `ubuntu-slim`, как в примере README для потребителей.
- Node.js в `ci.yml` — 26.15.1 (было 24.24.0).
- `generate-check`: инструменты манифеста доступны командам `go:generate` по имени (обёртки `tool shims` первыми в `PATH`), поэтому свежесть кода `buf generate` проверяется. Задача ставит `platform-ci` (`ci-install`). `.bin/` не считается новым файлом генерации.
- `ci-install` после скачивания пишет `ci-install: platform-ci vX.Y.Z — скачан и проверен <os>/<arch>`.
- `release-check`: статус CI — по всем запускам на коммите (раньше — по последнему). Хотя бы один неуспешный — отказ сразу; незавершённые — ожидание до `--ci-wait`, затем «дождитесь CI на <sha>: <url>». Проверка второго CI (GitLab) тоже учитывает все пайплайны на коммите и советует Retry в упавшем.
- `release-check`: ошибка даты раздела CHANGELOG называет ожидаемую дату «сегодня по UTC», не по местному времени.
- README: раздел «Модуль `examples/` в репозитории библиотеки»; расписание `vuln` — ежедневно, с обоснованием; GO-2026-6865 в сервисах с testcontainers; порядок выпуска — дата по UTC и ожидание CI; примеры закреплены на v0.6.0.
- CHANGELOG 0.4.0, «Что сделать руками»: пункт про `.go/` в `.gitignore` помечен «Проекты на GitLab».

### Изменено (ломающее)

- Эталон golangci-lint: `run.build-tags: [integration]`. Файлы `//go:build integration` теперь линтуются, и в них возможны новые замечания.
- Профиль золотого пути: forbidigo запрещает `http.DefaultServeMux`, `http.Handle`, `http.HandleFunc`, `http.ListenAndServe`, `http.ListenAndServeTLS` (pprof из `net/http/pprof` регистрируется на `DefaultServeMux`). Нужны свои `*http.ServeMux` и `*http.Server`; осознанное использование — `//nolint:forbidigo // <причина>`.

### Исправлено

- Панель Renovate: `lookupUpdates error` в `templates/*.yml`. Пара Task в компонентах GitLab хранит версию с префиксом `v` (`PLATFORM_CI_TASK_VERSION: "v3.55.0"`): по ней Renovate ищет выпуск для `currentDigest`, а без `v` запрос отвечал 404. Ссылка на архив принимает значение с `v` и без него.

### Что сделать руками

- `ci-ok` в `ci.yml` потребителя: `runs-on: ubuntu-26.04` заменить на `runs-on: ubuntu-slim` (README, «Настройки репозитория потребителя»). Имя обязательной проверки не меняется.
- `httpserver`, `pg`: удалить из `renovate.json` локальный `customManagers` для `examples/Taskfile.yml`, иначе файл будет извлечён дважды (до v0.6.0 он не срабатывал: каталог `examples/` был исключён). После перехода проверить: в панели Renovate `examples/Taskfile.yml` указан ровно один раз.
- `httpserver`, `pg` и другие библиотеки с `examples/`: PR Renovate на v0.6.0 строится ещё старым пресетом (`#v0.5.0`), который не читает `examples/`. Поднимите `?ref=` в `examples/Taskfile.yml` вручную в этом же PR, иначе `version-check` в `examples` упадёт. Следующие выпуски Renovate поднимет сам.
- `httpserver`: строка `"semanticCommits": "enabled"` в `renovate.json` лишняя — это теперь умолчание пресета.
- Исправить замечания линтера в `*_integration_test.go` и на `DefaultServeMux`, если они появились. `pg`: строка `run.build-tags: [integration]` в `.golangci.local.yml` лишняя (теперь в эталоне), её можно удалить.
- `contextcheck` в конструкторе без контекста (`New` передаёт `context.Background()` в стороннюю библиотеку): `//nolint:contextcheck // <причина>`, исключения в эталоне нет (README, `.golangci.local.yml`).
- `httpserver/examples`: запускать генерацию из `go:generate` (`//go:generate buf generate` в пакете модуля), тогда `generate-check` проверит свежесть `examples/gen/`. После этого и после удаления `customManagers` (выше) ADR 0004 `httpserver` закрыть пометкой «заменено».
- `core`, `otelx`, `httpserver`: расписание `ci.yml` — ежедневно, `cron: "17 4 * * *"` (было `17 4 * * 1`), как в README и соглашениях платформы.
- Сервисы с testcontainers: закрепить `github.com/klauspost/compress` не ниже v1.20.2, например v1.20.5 (GO-2026-6865, README, «Подключение сервиса» → «Остальное»).

## [0.5.0] - 2026-12-19

Готовые бинарники вместо компиляции в задачах CI: инструменты и `platform-ci` скачиваются с проверкой sha256, на обоих хостингах и локально одним механизмом. Решения — в ADR 0006 и спецификации v0.5.

### Ломающее изменение

Убраны переменные Taskfile и флаги CLI, задававшие версии инструментов. До `v1` минорная версия вправе ломать; проверено, что ни библиотеки платформы, ни шаблон, ни фикстуры эти переменные не задают.

| Что убрано | Замена |
|---|---|
| Переменные Taskfile `GOTESTSUM_VERSION`, `GOVULNCHECK_VERSION`, `GOLANGCI_LINT_VERSION` (`go.yml`), `GO_ARCH_LINT_VERSION`, `BUF_VERSION`, `KO_VERSION` (`service.yml`) | запись в `.platform-tools.yaml` (версия и хеш файла сумм выпуска инструмента); для отладки — `platform-ci tool run --version` (`go run`, строка в логе) |
| Флаги `platform-ci image` и `registry-login` `--ko-version`, `platform-ci proto-breaking` `--buf-version` | то же |

### Добавлено

- Манифест инструментов `toolset/manifest.yaml` (gotestsum, golangci-lint, go-arch-lint, buf, ko — бинарники; govulncheck — из исходников) со встроенным установщиком. На инструмент закреплена одна пара «версия + sha256 файла сумм выпуска»; Renovate обновляет её одним изменением (`github-release-attachments`, `currentDigest`).
- Подкоманда `platform-ci tool` (`run`, `install`, `path`, `list`): скачивает и проверяет бинарник, кладёт в `.bin/tools/<имя>/<версия>/` (каталог — `--dir` или `PLATFORM_CI_TOOLS_DIR`), запускает. Повторный вызов без сети.
- Дополнение манифеста `.platform-tools.yaml` в каталоге модуля: новая запись добавляется, запись с тем же именем заменяет встроенную целиком. Пресеты Renovate обновляют его так же, как манифест.
- Бинарники `platform-ci` во вложениях выпуска `ci`: `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64` и `checksums.txt`. Задачи корневого Taskfile `dist` (сборка с `-trimpath -buildvcs=false`, закреплённое окружение сборки, Go ровно `DIST_GO_VERSION`) и `dist-check` (формат и архитектура, `version` = тег; до публикации).
- Release создаётся атомарно: черновик, загрузка вложений, публикация (проверено: черновик и вложение тега не создают). `forge.CreateRelease` и `release-publish --assets-dir` принимают вложения (`ASSETS_DIR` у задачи `release-publish`); `checksums.txt` обязателен и покрывает все файлы. Вход `assets-task` у `release.yml`. Выпуск `ci` теперь требует включённых Immutable releases.
- Задача `dist-dry-run` корневого Taskfile и одноимённая задача `ci.yml` (PR и `main`): `dist VERSION=v0.0.0` с `dist-check` и `release-publish --dry-run --assets-dir dist` на временном CHANGELOG и пустом репозитории тегов — путь вложений проверяется до выпуска, без токена.
- Задача `release-assets` в `ci.yml` на теге: вложения совпадают с `checksums.txt`, `platform-ci_linux_amd64 version` = тег, `dist` пересобирается из исходника тега и совпадает побайтно (воспроизводимость).
- Задачи `ci-install` и `ci-install-service`: переменные `PLATFORM_CI_RELEASES_URL` (адрес вложений выпусков; точка для будущего зеркала) и служебная `PLATFORM_CI_INSTALL_REF` (для тестов). README: таблицы переменных `ASSETS_DIR`, `SECOND_CI_SKIPPED`, раздел «Инструменты и `platform-ci`».
- Тесты: `toolset`, `tool`, `forge` (вложения), `distcheck`, живая проверка манифеста против выпусков, `ci-install` против `httptest`, извлечение манифеста Renovate. Тест тонкости запрещает в workflows и компонентах `go install`, `go run` пакетов и `curl` чего-либо, кроме архива Task.

### Изменено

- `ci-install` и `ci-install-service` по ссылке `?ref=vX.Y.Z` скачивают бинарник `platform-ci` из выпуска того же тега и сверяют его с `checksums.txt` (вместо `go install`). Любой сбой скачивания или несовпадение суммы — ошибка. Ссылка не тег или платформа вне четырёх — `go install` с записью в логе. `curl` повторяет запрос (`--retry 3 --retry-delay 2 --retry-all-errors`).
- `lint-install` ставит golangci-lint через `platform-ci tool` (вместо `install.sh`); путь `.bin/golangci-lint` прежний.
- `gotestsum`, `govulncheck`, `go-arch-lint`, `buf`, `ko` запускаются через `platform-ci tool run`; govulncheck — `go run` той же версии (у него нет выпусков с вложениями), в логе одна строка с причиной. Ошибка скачивания или несовпадение хеша — ошибка, молчаливого перехода на `go run` нет.
- Фикстуры используют общий каталог инструментов `<репозиторий>/.bin/tools`.
- Пресеты Renovate: из `taskfiles/*.yml` и `Taskfile.yml` уходят строки версий инструментов, добавлен менеджер для манифеста и `.platform-tools.yaml`.
- `release-publish` после публикации релиза читает тег до пяти раз с паузами (в сумме до 30 с): ls-remote видит тег не сразу. Если тег так и не виден, ошибка говорит, что релиз опубликован, и называет команды проверки и запуска CI на теге.
- Релиз GitHub: перед удалением черновика после сбоя публикации выпуск читается и удаляется только при `draft: true`, иначе ошибка «проверьте вручную».
- Расхождение адаптеров: `assets-task` есть у `release.yml` и нет у `templates/release.yml` (вложения на GitLab не поддерживаются; условие снятия — README, «Перенос проекта между GitHub и GitLab»).

### Что сделать руками

- Новое требование к окружению: исходящий доступ к `github.com` и CDN вложений выпусков. Без него `ci-install` и `tool` падают с понятным текстом, перехода на компиляцию нет.
- `ci-install` по тегу требует `curl` и `sha256sum` (или `shasum`) на машине и в образе CI; раньше хватало Go. Образы `golang:` на Debian и раннеры GitHub их содержат, в `golang:*-alpine` `curl` нужно поставить (`apk add curl`).
- Проекты, задававшие переменные версий инструментов или флаги `--ko-version`/`--buf-version`: перейти на `.platform-tools.yaml` (таблица выше).
- Каталог `.bin/` (теперь с `.bin/tools`) уже в `.gitignore` потребителей, менять `.gitignore` не нужно.
- Для выпуска `ci`: Immutable releases в репозитории должны оставаться включёнными.

## [0.4.2] - 2026-12-19

### Изменено

- Кеш Go — на задачу в обоих адаптерах, общего кеша между задачами нет. Прежний общий кеш, который писала только задача `lint`, отменён.
  - GitHub: ключ `<задача>-<ОС>-<версия Go>-<хеш go.sum>`, запасной ключ — только той же задачи (`restore-keys`).
  - GitLab: ключ — только имя задачи (`cache:key: $CI_JOB_NAME_SLUG`, у матрицы `test` — с версией Go), без `go.sum`: запасных ключей по префиксу у GitLab нет, и MR с новым `go.sum` (Renovate) всегда был бы холодным. Старые версии модулей копятся в кеше; сброс — кнопка Clear runner caches (Build → Pipelines).
- Кеш пишется только на ветке по умолчанию; в PR и MR — только чтение. GitHub: `setup-go` с `cache: false`, чтение — `actions/cache/restore`, запись — `actions/cache/save` с условием на ветку по умолчанию (так же — кеш golangci-lint задачи `lint`). GitLab: `cache:policy: $PLATFORM_CI_CACHE_POLICY` — `pull` по умолчанию, `pull-push` правилом задачи на `$CI_DEFAULT_BRANCH`.
- Задача с токеном на запись (выпуск, публикация, открытие PR/MR) кеш не читает и не пишет: `image-publish`, `release.yml`, компонент `release`. `platform-upgrade` — тоже без кеша на обоих хостингах (на GitLab прежде читал общий кеш).
- Сборка образа без публикации (`image`, `ko-image`) идёт без готового кеша: на ветке по умолчанию вместо неё работает `image-publish`, который кеш не пишет.
- Первый запуск после обновления — с холодным кешем (новые ключи).

### Что сделать руками

- Проекты на GitLab: оставить включённой настройку **Use separate caches for protected branches** (Settings → CI/CD → General pipelines).
- Проекты на GitLab, которые переопределяют `rules` задач компонентов: добавить правило `if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH` с `variables: {PLATFORM_CI_CACHE_POLICY: pull-push}` (фрагмент — README, «Подключение на GitLab»), иначе кеш задачи не запишется.

### Самопроверка

- Тесты фикстур (`TestFixtureLibrary`, `TestFixtureService`, `TestFixtureIgnoresGoCache`) идут параллельно; у каждого свой `TMPDIR` (блокировка golangci-lint).
- Тесты правила кеша обоих адаптеров: `internal/workflows/cache_test.go`.

## [0.4.1] - 2026-12-19

### Исправлено

- Пайплайн тега в зеркале GitLab падал на сборке конфигурации (`contract job: undefined need`): компоненты фикстур в нём не подключаются, а GitLab проверяет `needs` и у задачи, исключённой `rules`. Все `needs` задачи `contract` — `optional: true`, это проверяет тест. Из-за ошибки `v0.4.0` не опубликован в каталоге CI/CD GitLab; компоненты по тегу `@v0.4.0` работают, в каталоге первая версия — `0.4.1`.
- README: пайплайны зеркала должны быть видны всем — `release-check` читает их статус без токена.

## [0.4.0] - 2026-12-19

Второй тонкий адаптер — компоненты GitLab CI/CD с теми же входами, задачами и файлами `.ci-out/`, что у workflows GitHub; публичное зеркало `gitlab.com/a1exv1/go-platform-ci` и его самопроверка на фикстурах. Решения и проверки на gitlab.com — в ADR 0005.

### Изменено

- `version-check`: ссылка адаптера принимается в двух формах — `job.workflow_ref` GitHub и ссылка компонента GitLab (`<сервер>/<путь>/<компонент>@<тег, SHA или ветка>`). Допустимые адреса `ci` по умолчанию — оба (GitHub и зеркало GitLab, переменная `CI_REPOS` в `taskfiles/go.yml`); адаптеры `ALLOWED_REPOS` больше не передают. Ломающее для форков: форк `ci` с другим адресом не проходит `version-check`, пока не задан `ALLOWED_REPOS`.
- `release.yml`: служебные входы `second-ci-url` и `skip-second-ci` — только для выпуска самого `ci` (проверка пайплайна зеркала на SHA выпуска; без проверки в Release добавляется строка «Адаптер GitLab в этой версии не проверен.»).
- Workflows GitHub выгружают `.ci-out/` артефактом во всех задачах (аддитивно, короткий срок, `if-no-files-found: ignore`).
- Артефакты `go-library.yml`: `<prefix>test-integration` — теперь весь `.ci-out/`, а не только `junit-integration.xml`; срок хранения `<prefix>test-go<версия>` и `<prefix>test-integration` — 7 дней (был срок по умолчанию). Новые артефакты называются `<prefix><задача>` (`lint`, `vuln`, …) и могут совпасть с артефактами потребителя того же имени в одном запуске — переименуйте свои.
- Пресеты Renovate: версии Go, образ `docker` и пара `PLATFORM_CI_TASK_VERSION` + `PLATFORM_CI_TASK_SHA256` в `templates/**` и `.gitlab-ci.yml`; ссылки `include: component` обновляет менеджер `gitlabci`; версия компонента, `?ref=` Taskfile и тег пресета — одна группа `go-platform-ci`.

### Добавлено

- Компоненты GitLab CI/CD `go-library`, `go-service`, `release`, `platform-upgrade` (`templates/`). Задача сборки образа без публикации — `ko-image` (`image` — зарезервированное слово GitLab CI); `artifact-prefix` — префикс имён задач; выпуск — ручная задача `release` в стадии `.post`. Все компоненты одного подключения должны быть одной версии.
- `forge` для GitLab (статус пайплайна на коммите, создание релиза): `CI_API_V4_URL`, токен `GITLAB_TOKEN` или `CI_JOB_TOKEN`.
- Подкоманда `platform-ci registry-login` и задача `registry-login`: вход ko в реестр GitLab, пароль через stdin.
- Зеркало: `mirror.yml` (отправка `main`), задача `mirror` в `release-ci.yml` (отправка и сверка тега), задачи `mirror-push`, `mirror-verify`; корневой `.gitlab-ci.yml` — самопроверка на фикстурах и релиз каталога по тегу.
- Контрактный тест двух адаптеров: статический (`internal/workflows`; перечень расхождений сверяется с таблицей README) и рантайм-сверка `.ci-out/` фикстур с `tests/ci-out.golden` (`task test-contract`, задача `contract` в `ci.yml` и `.gitlab-ci.yml`).
- Тест тонкости распространён на `templates/`.
- README: «Подключение на GitLab», «Перенос проекта между GitHub и GitLab», «Выпуск `ci` с зеркалом».

### Что сделать руками

- Проекты на GitLab: подключить компоненты ссылкой `component: gitlab.com/a1exv1/go-platform-ci/<имя>@vX.Y.Z` (README, «Подключение на GitLab»); `include: remote` не поддерживается.
- Проекты на GitLab: задать в `.gitlab-ci.yml` блок `workflow:rules` против двойных пайплайнов ветки и MR (фрагмент — README, «Подключение на GitLab»); не заводить переменную CI `GITLAB_TOKEN` — с ней `release` действует от имени владельца токена.
- Свой экземпляр GitLab: зеркало `ci` — по пути `a1exv1/go-platform-ci` (вложенное подключение `go-library` в `go-service` идёт на `$CI_SERVER_FQDN/a1exv1/go-platform-ci`).
- Проекты на GitLab: в `.gitignore` добавить `.go/` (кеш модулей и сборки в компонентах GitLab).
- Форк `ci`: задать `ALLOWED_REPOS` с адресом форка.

## [0.3.0] - 2026-12-18

Логика CI ушла из YAML в задачи и CLI: задачи пишут отчёты и значения в каталог `.ci-out/` (единый контракт для любого CI), операции хостинга — в CLI, workflows GitHub стали тонкими. Решения — в ADR 0004.

### Изменено (ломающее)

- Отчёты задач — в `.ci-out/` модуля, а не в корне: `report.xml` → `.ci-out/junit.xml`, `coverage.out` → `.ci-out/coverage.out`, `golangci.sarif` → `.ci-out/lint.sarif`. Таблица файлов и ключей — в README («Контракт `.ci-out/`»).
- `lint` пишет SARIF и Code Climate за один запуск; пути в отчётах (и в Cobertura) — от корня репозитория.
- `release-check`: `TAGS_FILE` больше не обязателен — теги читаются `git ls-remote`; новые переменные `BRANCH` и `CI_WORKFLOW` (ветка не ушла вперёд, запуск CI на коммите).
- `platform-upgrade` (задача и подкоманда) сравнивает с наибольшим тегом `vX.Y.Z` шаблона по git-адресу `TEMPLATE_URL` (`--template-url`), а не с последним релизом; без `--latest` CLI обращается к git (режим «только прочитать» — `--check`).
- `proto-breaking` сам выбирает базу: в PR/MR — `origin/<целевая ветка>` (с `subdir` модуля), вне CI — локальная ветка `BASE` (`main`); вне PR/MR в CI — пропуск. `BUF_AGAINST` по умолчанию пуст и перекрывает выбор.
- `image`: версия, коммит, репозиторий, тег и метки OCI вычисляет CLI (`platform-ci image`); `KO_ARGS` больше не нужен для тегов и меток. Новая переменная `IMAGE_NAME`; в CI репозиторий по умолчанию — `ghcr.io/<owner>/<repo>` (GitHub) или `$CI_REGISTRY_IMAGE` (GitLab).
- `go-service.yml`: задачи `setup` больше нет (версия Go — выражением входа, версия сборки и образ — из `task image`); выход `version` заполнен и без публикации.
- `platform-upgrade.yml`: вход `template-repository` заменён на `template-url` (git-адрес); вход `token-source` удалён.
- Имена артефактов `go-library.yml`: `<prefix>junit-go<версия>` → `<prefix>test-go<версия>` (весь `.ci-out/`), новый `<prefix>test-integration`.

### Добавлено

- Подкоманды `platform-ci`: `test-report` (сводка и Cobertura), `release-publish` (тег и релиз через API хостинга, `--dry-run`), `image`, `proto-breaking`.
- Задачи `release-publish` (`go.yml`); переменные `TEST_TITLE`, `BRANCH`, `CI_WORKFLOW`, `DRY_RUN`, `IMAGE_NAME`, `BASE`, `TEMPLATE_URL`.
- `.ci-out/integration.env`, `image.env`, `platform-upgrade.env` с ключами `PLATFORM_CI_*`; сводки Markdown `.ci-out/summary/<задача>.md`; `coverage.xml` (Cobertura).
- `platform-ci env`: ключ `PLATFORM_CI_REGISTRY_IMAGE`. Ошибки подкоманд на GitHub печатаются ещё и аннотацией `::error`.
- Выходы `platform-upgrade.yml`: `current`, `latest`, `upgrade`.
- Тест тонкости адаптера и проверки workflows на Go (`internal/workflows`, `task test-workflows`).

### Удалено

- `scripts/test/workflows_test.sh`; переменная корневого Taskfile `YQ_VERSION`.
- Логика оболочки в workflows: разбор digest, вычисление версии и имени образа, выбор базы `proto-breaking`, вызовы `gh api`/`jq` в `release.yml` и `platform-upgrade.yml`.

### Что сделать руками

- Поднять версию `ci` до `v0.3.0` во всех трёх местах одним PR (группа Renovate `go-platform-ci`).
- `.gitignore`: добавить `.ci-out/`; строки `coverage.out`, `report.xml`, `golangci.sarif` можно убрать.
- Свои шаги или скрипты, читавшие `report.xml`, `coverage.out` или `golangci.sarif` в корне модуля, перевести на `.ci-out/`.
- `platform-upgrade.yml`: `template-repository: <owner>/<repo>` заменить на `template-url: https://github.com/<owner>/<repo>.git`; `token-source` убрать.
- Если `task image` вызывался со своими `KO_ARGS` для `--tags`/`--image-label` или с `BUF_AGAINST=.git#branch=main` — убрать: это теперь делает CLI.
- Тег шаблона `vX.Y.Z` ставит только его выпуск: `platform-upgrade` берёт наибольший тег и тег, поставленный вручную, не отличит.

## [0.2.0] - 2026-12-18

Логика скриптов и эталон линтера переехали в CLI `platform-ci` на Go; общий слой больше не привязан к GitHub. Решения и замеры — в ADR 0003.

### Изменено (ломающее)

- Правило depguard эталона `platform` разделено: `hygiene` (гигиена) и правила профиля золотого пути `golden-di`, `golden-config`, `golden-grpc`, `golden-logging`. Имена правил — публичный контракт; тексты `desc` — «не нужно и не поставляется», а не «запрещено».
- Эталон golangci-lint встроен в CLI в двух слоях (`golangci/hygiene.yml`, `golangci/golden-path.yml`); `golangci/base.yml` удалён. `lint-config` больше не скачивает эталон и работает без сети.
- Include общего Taskfile обязан быть git-адресом с `?ref=vX.Y.Z`: из него задача `ci-install` берёт версию CLI.
- `goimports.local-prefixes` по умолчанию: для модуля платформы — `github.com/a1exv1/go-platform` (как раньше), для остальных — путь модуля из `go.mod`.
- Пресет `service`: модули `github.com/a1exv1/go-platform-*` больше не выключены, а обновляются одной группой `go-platform modules` (ADR 0008 шаблона).
- В `release.yml` новый шаг до создания тега: `proxy.golang.org` должен отдать модуль по SHA коммита. Приватному репозиторию — вход `proxy-check: false`.
- Для задач с CLI нужен Go 1.26 или новее.

### Добавлено

- CLI `platform-ci` (`cmd/platform-ci`): подкоманды `lint-config`, `version-check`, `release-check`, `release-notes`, `platform-upgrade`, `env`, `version`. Ставится задачами `ci-install` (`go.yml`) и `ci-install-service` (`service.yml`) в `.bin/`: удалённо — `go install` версии из `?ref=`, локально — сборка из рабочей копии.
- `null` в `.golangci.local.yml` отключает правило эталона (`linters.settings.depguard.rules.<имя>: null`) для проектов вне платформы; модуль платформы правила отключать не может; отключённые правила печатаются при каждой сборке.
- Переменные Taskfile `PLATFORM_MODULE_PREFIX`, `GOIMPORTS_LOCAL_PREFIX`, `RELEASE_PROXY_CHECK`; задачи `version-check`, `release-check`, `release-notes` (`go.yml`) и `platform-upgrade` (`service.yml`).
- `version-check` понимает адреса include на любом хосте (https, ssh, `git@`) и список допустимых адресов репозитория `ci`; `release-check` принимает ссылки CHANGELOG в формах GitHub и GitLab; `env` нормализует окружение GitHub Actions и GitLab CI в ключи `PLATFORM_CI_*` (таблица — в README).
- Вход `trusted-hosts` во всех reusable workflow; во `release.yml` и `platform-upgrade.yml` — ещё `go-version` и `task-version`.
- CI корневого модуля через `go-library.yml`; проверки фикстур (тег `integration`) и Renovate (тег `renovate`, своя задача CI с Node.js 24) — тесты на Go (`internal/fixtures`).

### Удалено

- `scripts/version-check.sh`, `release-check.sh`, `release-notes.sh`, `platform-upgrade.sh`, `golangci-base-url.sh` и их тесты; workflows больше не делают второй checkout `go-platform-ci`.
- Переменные Taskfile `YQ_VERSION` и `PLATFORM_TASKFILE`; yq для слияния конфигов не нужен.
- Копии документов шаблона в `docs/platform/`: источник — репозиторий `go-platform-template`.

### Что сделать руками

- Поднять версию `ci` до `v0.2.0` во всех трёх местах одним PR (вызов workflow, `?ref=` в `Taskfile.yml`, тег пресета; группа Renovate `go-platform-ci` так и делает): адаптер `v0.2.0` вызывает задачу `version-check`, которой нет в Taskfile `v0.1.0`.
- В `.golangci.local.yml` заменить ссылки на правило `platform` (если были) на `hygiene` или `golden-*`; вместо копирования эталона ради отключения правила — `null`.
- Include Taskfile — только git-адрес с `?ref=vX.Y.Z` (не `raw.githubusercontent.com` и не локальный путь).
- `.bin/` уже в `.gitignore` (там теперь и `platform-ci`); убедиться, что в CI доступен Go 1.26+.
- Приватный репозиторий: в вызове `release.yml` передать `proxy-check: false` (локально `task release-check` пропускает модули под `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, в том числе заданные через `go env -w`).

## [0.1.0] - 2026-12-18

Первый выпуск. Подключение и таблицы входов — в README, решения — в ADR 0002.

### Добавлено

- Reusable workflow `go-library.yml` для библиотек: `version-check`, `lint` с SARIF в code scanning, `tidy`, `generate`, `test` по матрице Go 1.26.12 и 1.27.5 (итог и покрытие в сводке задачи, JUnit артефактом), `integration` (только при наличии `*_integration_test.go`), `vuln`. По расписанию выполняется только `vuln`.
- Reusable workflow `go-service.yml` для сервисов: всё из `go-library.yml` плюс `arch-lint`, `proto` (`proto-breaking` против целевой ветки PR) и образ ko. Образ публикуется в `ghcr.io/<owner>/<repo>` только при push или `workflow_dispatch` по `main` или тегу `v*` и только после успешных проверок. Выходы `image` (с digest) и `version`.
- Reusable workflow `release.yml`: выпуск по кнопке — проверки (`main`, CHANGELOG, теги, зелёный CI на коммите), затем тег и неизменяемый GitHub Release с текстом раздела CHANGELOG; после создания проверяется, что тег указывает на проверенный коммит. Вход `dispatch-workflow` запускает указанный workflow на новом теге: события от `GITHUB_TOKEN` запусков не создают, кроме `workflow_dispatch` (документация GitHub, «Triggering a workflow from a workflow»), поэтому так сервис публикует образ `vX.Y.Z`. Вызывающая задача выдаёт `actions: write`.
- Reusable workflow `platform-upgrade.yml` (заглушка): сообщает в сводке задачи, что вышла новая версия шаблона.
- Taskfile-модули `taskfiles/go.yml` (`lint`, `test`, `test-integration`, `cover`, `vuln`, `tidy`, `tidy-check`, `generate-check`, `deps-outdated` и служебные) и `taskfiles/service.yml` (`arch-lint`, `proto-lint`, `proto-breaking`, `image`). Версии инструментов задаются переменными в модулях, инструменты запускаются через `go run`; `tools/go.mod` у потребителей не нужен.
- Эталонный конфиг `golangci/base.yml`; задача `lint-config` дописывает к нему `.golangci.local.yml` потребителя.
- Пресеты Renovate `default`, `library`, `service`, `template`: обновление версий инструментов, Task и Go (только патчи), закреплённых по SHA actions, а также всех ссылок на `go-platform-ci` одним PR; мажорные обновления — через Dependency Dashboard; `go mod tidy` после обновления `go.mod`.
- Скрипты `version-check.sh`, `release-check.sh`, `release-notes.sh`, `platform-upgrade.sh`, `golangci-base-url.sh` с тестами; фикстуры библиотеки и сервиса с положительными и отрицательными проверками.
- CI самого репозитория: actionlint, zizmor, `renovate-config-validator`, тесты скриптов, фикстуры через локальные вызовы workflows и итоговая проверка `ci-ok`.

### Не сделано

- Аттестация происхождения образа: актуальный `actions/attest` требует ещё права `artifact-metadata: write`.
- Запрет создания тегов `v*` в ruleset: в репозитории личного аккаунта GitHub не принимает GitHub Actions в список обхода. Теги создаются только workflow `release` — по правилу, изменить или удалить их нельзя.
- `KO_BASE_IMAGE` закреплён только тегом `nonroot`, Renovate его не обновит.
- Задача `tools-update`.
- Группировка PR Renovate и PR об уязвимостях в пресете `library` проверены только статически, до установки приложения Mend Renovate.

[Unreleased]: https://github.com/a1exv1/go-platform-ci/compare/v0.8.1...HEAD
[0.8.1]: https://github.com/a1exv1/go-platform-ci/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.4.2...v0.5.0
[0.4.2]: https://github.com/a1exv1/go-platform-ci/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/a1exv1/go-platform-ci/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/a1exv1/go-platform-ci/releases/tag/v0.1.0
