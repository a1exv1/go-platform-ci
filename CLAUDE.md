# CLAUDE.md — go-platform-ci

`github.com/a1exv1/go-platform-ci` — единое место, где задаётся всё, что должно одинаково и централизованно обновляться во всех репозиториях платформы: в библиотеках `github.com/a1exv1/go-platform-core`, `go-platform-httpserver`, `go-platform-pg` и в сервисах из шаблона `go-platform-template`. Хостинг — публичный GitHub. Сюда входят:
- CLI `platform-ci` на Go (`cmd/platform-ci`, `internal/`): логика платформы, не зависящая от CI;
- общие Taskfile-модули (`taskfiles/`);
- компоненты GitLab CI/CD (`templates/`) и корневой `.gitlab-ci.yml` — самопроверка и релиз каталога в зеркале `gitlab.com/a1exv1/go-platform-ci`;
- манифест инструментов и установщик бинарников — Go-пакет `toolset/` (`manifest.yaml`, встроен в CLI), подкоманда `platform-ci tool`; дополнения — `.platform-tools.platform.yaml` (платформа) и `.platform-tools.yaml` (автор);
- эталонная конфигурация golangci-lint в двух слоях — Go-пакет `golangci/` со встроенными YAML;
- общие пресеты Renovate (`renovate/`);
- адаптер GitHub Actions — переиспользуемые workflows (`.github/workflows/`), зеркалирование (`mirror.yml`);
- фикстуры (`tests/`: библиотека, сервис и сервис без proto), интеграционные тесты на них (`internal/fixtures/`) и тест тонкости с проверками workflows (`internal/workflows/`).

GitLab — не хостинг этого репозитория, а цель платформы: проекты на ней могут жить в GitLab. Поэтому логика — в CLI и Taskfile, CLI понимает окружение и адреса обоих хостингов, а workflows GitHub только организуют задачи (ADR 0009 шаблона).

Общение и документы — на русском.

## Обязательно к прочтению

1. [docs/superpowers/specs/2026-12-18-ci-design.md](docs/superpowers/specs/2026-12-18-ci-design.md) — спецификация этого репозитория.
2. [docs/adr/0001-verified-stack.md](docs/adr/0001-verified-stack.md) — проверенный стек и версии инструментов.
3. [docs/adr/0003-cli-delivery.md](docs/adr/0003-cli-delivery.md) — CLI `platform-ci`: доставка, версия, проверка прокси, решения v0.2.
4. [docs/adr/0004-ci-out-contract.md](docs/adr/0004-ci-out-contract.md) — контракт `.ci-out/`, операции хостинга в CLI, тонкий адаптер и тест тонкости (v0.3).
5. [docs/adr/0005-gitlab-adapter.md](docs/adr/0005-gitlab-adapter.md) — адаптер GitLab, зеркало, самопроверка и контрактный тест (v0.4).
6. [docs/adr/0006-platform-ci-release-binaries.md](docs/adr/0006-platform-ci-release-binaries.md) — бинарники `platform-ci` из выпуска и доверие неизменяемому выпуску (v0.5); спецификация — [2026-12-19-ci-v0.5-tool-binaries-design.md](docs/superpowers/specs/2026-12-19-ci-v0.5-tool-binaries-design.md).
7. [docs/adr/0007-v0.6-consumer-findings.md](docs/adr/0007-v0.6-consumer-findings.md) — находки потребителей v0.6: Renovate (пара Task, `examples/`, задержка выпусков), раннеры, проверки.
8. [docs/adr/0008-v0.7-service-without-proto.md](docs/adr/0008-v0.7-service-without-proto.md) — сервис без proto (`proto-lint`), общая задача `generate`, файлы платформы и автора (`.golangci.platform.yml`, `.platform-tools.platform.yaml`, `arch-config`), общее слияние YAML (v0.7).
9. [docs/adr/0009-v0.8-private-repos-and-progress.md](docs/adr/0009-v0.8-private-repos-and-progress.md) — приватный репозиторий (видимость, SARIF или сводка и аннотации, `proxy-check`), свои приватные модули (`go-private`, `go-private-token`), прогресс загрузки (v0.8).
10. [docs/adr/0010-v0.8.1-bot-prs-nested-modules.md](docs/adr/0010-v0.8.1-bot-prs-nested-modules.md) — PR ботов с вложенным модулем: один источник PR — Renovate, `gomodTidyAll`, целевые настройки Dependabot (v0.8.1).
11. Документы шаблона (источник — репозиторий `go-platform-template`, копий здесь нет): [conventions.md](https://github.com/a1exv1/go-platform-template/blob/main/docs/platform/conventions.md), ADR [0007](https://github.com/a1exv1/go-platform-template/blob/main/docs/adr/0007-contracts-vs-golden-path.md) (контракты и золотой путь), [0008](https://github.com/a1exv1/go-platform-template/blob/main/docs/adr/0008-library-delivery.md) (доставка библиотек), [0009](https://github.com/a1exv1/go-platform-template/blob/main/docs/adr/0009-ci-portable-layers.md) (переносимые слои CI). При расхождении с ними по устройству `ci` верны спецификации и ADR этого репозитория.

## Правила работы

- Сначала проверяй, потом пиши. Синтаксис GitHub Actions, версии образов и инструментов сверяй с документацией на текущую дату, а не по памяти.
- Изменения в этом репозитории ломают все репозитории сразу. Поэтому всё версионируется тегами, потребители закрепляют полную версию `vX.Y.Z` (плавающих тегов нет), а ломающие изменения выходят только в новой мажорной версии и записываются в CHANGELOG.
- Каждый workflow, Taskfile-модуль и подкоманда CLI проверяется в CI этого репозитория: юнит-тестами, на фикстуре или тестовом проекте, а не только «на глаз». Полная проверка — `task check`.
- Коммиты, пуши и теги — только с согласия пользователя. То же для создания репозитория на GitHub и изменения его настроек.

## Где что лежит

- Спецификации — `docs/superpowers/specs/`, планы — `docs/superpowers/plans/`, решения — `docs/adr/NNNN-<slug>.md`.
- Компоненты GitLab — `templates/<имя>.yml`; пайплайн зеркала — `.gitlab-ci.yml` (выполняется только в зеркале).
- Временное — `.scratch/` (не коммитится).
- Имена файлов — латиницей в kebab-case.

## Личные настройки

Локальные пути, внешние образцы и прочее, что не должно попасть в репозиторий, лежат в `CLAUDE.local.md` (не коммитится).
