# CLAUDE.md — go-platform-ci

`github.com/a1exv1/go-platform-ci` — единое место, где задаётся всё, что должно одинаково и централизованно обновляться во всех репозиториях платформы: в библиотеках `github.com/a1exv1/go-platform-core`, `go-platform-httpserver`, `go-platform-pg` и в сервисах из шаблона `go-platform-template`. Хостинг — публичный GitHub. Сюда входят:
- переиспользуемые workflows GitHub Actions (reusable workflows);
- общие Taskfile-модули (`taskfiles/`);
- эталонная конфигурация golangci-lint (`golangci/`);
- общие пресеты Renovate (`renovate/`);
- вспомогательные скрипты и их тесты (`scripts/`, `tests/`).

Общение и документы — на русском.

## Обязательно к прочтению

1. [docs/superpowers/specs/2026-12-18-ci-design.md](docs/superpowers/specs/2026-12-18-ci-design.md) — спецификация этого репозитория.
2. [docs/adr/0001-verified-stack.md](docs/adr/0001-verified-stack.md) — проверенный стек и версии инструментов.
3. [docs/platform/conventions.md](docs/platform/conventions.md) — соглашения платформы. Это копия оригинала из `../template/docs/platform/`, она написана до миграции на GitHub и устарела: упоминания GitLab неактуальны, пока копию не обновят. При расхождении верны спецификация и ADR 0001.
4. [docs/platform/adr-template-release-train.md](docs/platform/adr-template-release-train.md) и [docs/platform/adr-api-proto-first.md](docs/platform/adr-api-proto-first.md) — тоже копии, те же оговорки.

## Правила работы

- Сначала проверяй, потом пиши. Синтаксис GitHub Actions, версии образов и инструментов сверяй с документацией на текущую дату, а не по памяти.
- Изменения в этом репозитории ломают все репозитории сразу. Поэтому всё версионируется тегами, потребители закрепляют полную версию `vX.Y.Z` (плавающих тегов нет), а ломающие изменения выходят только в новой мажорной версии и записываются в CHANGELOG.
- Каждый workflow, Taskfile-модуль и скрипт проверяется в CI этого репозитория на тестовом проекте или фикстуре, а не только «на глаз».
- Коммиты, пуши и теги — только с согласия пользователя. То же для создания репозитория на GitHub и изменения его настроек.

## Где что лежит

- Спецификации — `docs/superpowers/specs/`, планы — `docs/superpowers/plans/`, решения — `docs/adr/NNNN-<slug>.md`.
- Временное — `.scratch/` (не коммитится).
- Имена файлов — латиницей в kebab-case.

## Личные настройки

Локальные пути, внешние образцы и прочее, что не должно попасть в репозиторий, лежат в `CLAUDE.local.md` (не коммитится).
