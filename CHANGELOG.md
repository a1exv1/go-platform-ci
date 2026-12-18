# Changelog

Формат — [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), версии — [SemVer](https://semver.org/lang/ru/).

## [Unreleased]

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

[Unreleased]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/a1exv1/go-platform-ci/releases/tag/v0.1.0
