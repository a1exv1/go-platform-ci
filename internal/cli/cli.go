// Package cli разбирает подкоманды platform-ci и вызывает их.
package cli

import (
	"context"
	"fmt"
	"io"
	"runtime/debug"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// Env — окружение подкоманды: потоки вывода и чтение переменных окружения.
type Env struct {
	Stdout, Stderr io.Writer
	Getenv         func(string) string
}

// Command — подкоманда platform-ci.
type Command struct {
	Name    string
	Summary string
	Run     func(ctx context.Context, args []string, env Env) int
}

func commands() []Command {
	return []Command{
		{Name: "arch-config", Summary: "собрать .go-arch-lint.yml из .go-arch-lint.platform.yml и .go-arch-lint.local.yml", Run: runArchConfig},
		{Name: "env", Summary: "окружение CI строками KEY=value", Run: runEnv},
		{Name: "image", Summary: "собрать образ ko и записать .ci-out/image.env", Run: runImage},
		{Name: "lint-report", Summary: "сводка Markdown и аннотации CI по отчёту Code Climate golangci-lint", Run: runLintReport},
		{Name: "lint-config", Summary: "собрать .golangci.yml из эталона, .golangci.platform.yml и .golangci.local.yml", Run: runLintConfig},
		{Name: "platform-upgrade", Summary: "версия шаблона в .platform.yaml против последней", Run: runPlatformUpgrade},
		{Name: "proto-lint", Summary: "buf lint; сервис без .proto и buf.yaml — пропуск", Run: runProtoLint},
		{Name: "proto-breaking", Summary: "buf breaking против целевой ветки PR/MR или локальной ветки", Run: runProtoBreaking},
		{Name: "registry-login", Summary: "войти во встроенный реестр через ko login (пароль только через stdin)", Run: runRegistryLogin},
		{Name: "repo-visibility", Summary: "видимость репозитория (public, private, internal, unknown) в .ci-out/repo-visibility.env", Run: runRepoVisibility},
		{Name: "release-check", Summary: "проверка перед выпуском: CHANGELOG, теги, модуль в proxy.golang.org", Run: runReleaseCheck},
		{Name: "release-publish", Summary: "создать тег и релиз после повторной проверки (--dry-run — без изменений)", Run: runReleasePublish},
		{Name: "release-notes", Summary: "текст раздела версии из CHANGELOG", Run: runReleaseNotes},
		{Name: "test-report", Summary: "сводка Markdown и Cobertura по итогам тестов", Run: runTestReport},
		{Name: "tool", Summary: "поставить и запустить инструмент из манифеста: run, install, path, list", Run: runToolCmd},
		{Name: "version-check", Summary: "версия адаптера = ?ref= в include общих Taskfile", Run: runVersionCheck},
		{Name: "version", Summary: "версия platform-ci", Run: runVersion},
	}
}

// Run выполняет platform-ci с аргументами args (без имени программы) и возвращает код выхода:
// 0 — успех, 1 — найдена проблема, 2 — неверные аргументы или входные файлы.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	env := Env{Stdout: stdout, Stderr: stderr, Getenv: getenv}
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	for _, c := range commands() {
		if c.Name == args[0] {
			return c.Run(ctx, args[1:], env)
		}
	}
	fmt.Fprintf(stderr, "platform-ci: неизвестная подкоманда %q\n", args[0])
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	var b strings.Builder
	b.WriteString("использование: platform-ci <подкоманда> [флаги]\n\nподкоманды:\n")
	for _, c := range commands() {
		fmt.Fprintf(&b, "  %-18s %s\n", c.Name, c.Summary)
	}
	fmt.Fprint(w, b.String())
}

// version — версия выпуска, задаётся при сборке: -ldflags "-X github.com/a1exv1/go-platform-ci/internal/cli.version=vX.Y.Z"
// (задача dist корневого Taskfile). У go install и go build без -ldflags пуста.
var version string

// Version — версия platform-ci. Сначала версия выпуска из -ldflags (бинарники выпуска собираются
// с -buildvcs=false, и данных VCS в них нет). Иначе версия модуля из сборки: у go install <модуль>@vX.Y.Z это vX.Y.Z;
// у go build в git-репозитории Go 1.24+ ставит версию из VCS (например v0.2.0+dirty
// или псевдоверсию); без сведений о версии — devel.
func Version() string {
	if version != "" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok || bi.Main.Version == "" || bi.Main.Version == "(devel)" {
		return "devel"
	}
	return bi.Main.Version
}

func runEnv(_ context.Context, args []string, env Env) int {
	if len(args) != 0 {
		fmt.Fprintln(env.Stderr, "env: аргументов нет")
		return 2
	}
	for _, l := range cienv.Detect(env.Getenv).Lines() {
		fmt.Fprintln(env.Stdout, l)
	}
	return 0
}

func runVersion(_ context.Context, _ []string, env Env) int {
	fmt.Fprintln(env.Stdout, Version())
	return 0
}
