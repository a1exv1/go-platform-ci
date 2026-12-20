package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/forge"
)

// visibilityUnknown — значение PLATFORM_CI_REPO_VISIBILITY, когда видимость определить не удалось.
const visibilityUnknown = "unknown"

// resolveVisibility — видимость репозитория в CI: сначала из окружения (событие GitHub,
// CI_PROJECT_VISIBILITY GitLab), без него — запросом к API хостинга. from — откуда значение.
// Вне CI — ошибка: репозитория нет.
func resolveVisibility(ctx context.Context, env Env, ci cienv.Env, o forge.Options) (vis, from string, err error) {
	if ci.Host == "local" && o.Kind == "" {
		return "", "", fmt.Errorf("запуск вне CI: укажите --forge и --repo")
	}
	if v := cienv.Visibility(env.Getenv, os.ReadFile); v != "" && o.Kind == "" {
		return v, "окружение CI", nil
	}
	f, err := newForge(ci, env.Getenv, o)
	if err != nil {
		return "", "", err
	}
	v, err := f.Visibility(ctx)
	if err != nil {
		return "", "", fmt.Errorf("запрос к API хостинга: %w", err)
	}
	return v, "API хостинга", nil
}

// runRepoVisibility записывает видимость репозитория в .ci-out/repo-visibility.env
// (PLATFORM_CI_REPO_VISIBILITY: public, private, internal или unknown). Ошибка определения — не
// падение, а unknown с предупреждением: адаптер по unknown ведёт себя как в непубличном репозитории.
func runRepoVisibility(ctx context.Context, args []string, env Env) int {
	const cmd = "repo-visibility"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	envFile := fs.String("env", ".ci-out/repo-visibility.env", "куда записать repo-visibility.env")
	var fo forgeFlags
	fo.register(fs)
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if err := ciout.Remove(*envFile); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	vis, from, err := resolveVisibility(ctx, env, ci, fo.options())
	if err != nil {
		vis = visibilityUnknown
		fmt.Fprintf(env.Stderr, "%s: видимость репозитория не определена, считаю его непубличным: %v\n", cmd, err)
	} else {
		fmt.Fprintf(env.Stdout, "%s: репозиторий %s (%s)\n", cmd, vis, from)
	}
	if err := ciout.WriteEnv(*envFile, [][2]string{{"PLATFORM_CI_REPO_VISIBILITY", vis}}); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	return 0
}
