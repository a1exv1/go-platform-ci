package cli

import (
	"context"
	"fmt"
	"strconv"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/upgrade"
)

// DefaultTemplateURL — git-адрес шаблона сервисов платформы.
const DefaultTemplateURL = "https://github.com/a1exv1/go-platform-template.git"

// runPlatformUpgrade сравнивает версию шаблона в .platform.yaml с наибольшим тегом vX.Y.Z шаблона.
// Последняя версия шаблона — наибольший тег через git ls-remote, а не релиз через API: шаблон может
// жить на другом хостинге, чем сервис. Допущение: теги шаблона создаёт только его выпуск вместе с
// релизом; тег, созданный руками, — нарушение процесса, и отличить его здесь нельзя.
func runPlatformUpgrade(ctx context.Context, args []string, env Env) int {
	const cmd = "platform-upgrade"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	file := fs.String("file", ".platform.yaml", "файл с верхнеуровневой строкой template: vX.Y.Z")
	templateURL := fs.String("template-url", DefaultTemplateURL, "git-адрес шаблона: последняя версия — его наибольший тег vX.Y.Z")
	latest := fs.String("latest", "", "последняя версия шаблона vX.Y.Z без обращения к git; пусто — по --template-url")
	check := fs.Bool("check", false, "только проверить файл, без поиска последней версии")
	envFile := fs.String("env", "", "куда записать platform-upgrade.env; пусто — не писать")
	summary := fs.String("summary", "", "куда записать сводку Markdown; пусто — не писать")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if err := ciout.Remove(*envFile, *summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	b, ok := readFile(cmd, *file, env.Stderr)
	if !ok {
		return 2
	}
	// Сначала файл: без него ошибка, даже если шаблон недоступен.
	cur, err := upgrade.Compare(b, "")
	if err != nil {
		fail(env, cmd, "%s: %v", *file, err)
		return 2
	}
	if *check {
		fmt.Fprintln(env.Stdout, cur.String())
		return 0
	}
	lv := *latest
	if lv == "" {
		r := gitremote.Remote{URL: *templateURL, Auth: gitremote.Auth(ci, env.Getenv, *templateURL), Run: gitRun}
		if lv, err = r.Latest(ctx); err != nil {
			fail(env, cmd, "не удалось получить теги шаблона %s: %v", *templateURL, err)
			return 1
		}
	}
	res := upgrade.Result{Current: cur.Current}
	if lv != "" {
		if res, err = upgrade.Compare(b, lv); err != nil {
			fail(env, cmd, "%v", err)
			return 2
		}
	}
	line := fmt.Sprintf("current=%s latest=%s upgrade=%t", res.Current, res.Latest, res.Upgrade)
	fmt.Fprintln(env.Stdout, line)
	if *envFile != "" {
		if err := ciout.WriteEnv(*envFile, [][2]string{
			{"PLATFORM_CI_TEMPLATE_CURRENT", res.Current},
			{"PLATFORM_CI_TEMPLATE_LATEST", res.Latest},
			{"PLATFORM_CI_TEMPLATE_UPGRADE", strconv.FormatBool(res.Upgrade)},
		}); err != nil {
			fail(env, cmd, "%v", err)
			return 2
		}
	}
	if *summary != "" {
		var text string
		switch {
		case res.Latest == "":
			text = fmt.Sprintf("### Обновление шаблона: у %s нет тегов vX.Y.Z, обновления нет\n", *templateURL)
		case res.Upgrade:
			text = fmt.Sprintf("### Доступен шаблон %s (сейчас %s)\n\n`new upgrade` ещё не реализован — обновите вручную.\n", res.Latest, res.Current)
		default:
			text = fmt.Sprintf("### Шаблон актуален: %s (последний %s)\n", res.Current, res.Latest)
		}
		return writeSummary(env, cmd, *summary, text)
	}
	return 0
}
