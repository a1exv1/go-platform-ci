package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/release"
)

// secondCINote — пометка выпуска, у которого не проверен второй CI.
const secondCINote = "Адаптер GitLab в этой версии не проверен."

// runReleasePublish создаёт тег и релиз после проверок. Единственная подкоманда, которая пишет на сервер;
// --dry-run показывает, что было бы создано, и ничего не меняет.
func runReleasePublish(ctx context.Context, args []string, env Env) int {
	const cmd = "release-publish"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	version := fs.String("version", "", "выпускаемая версия vX.Y.Z (обязательно)")
	changelog := fs.String("changelog", "CHANGELOG.md", "путь к CHANGELOG")
	today := fs.String("today", time.Now().UTC().Format(time.DateOnly), "дата выпуска YYYY-MM-DD (UTC)")
	repoURL := fs.String("repo-url", ci.RepoURL(), "адрес репозитория (по умолчанию из окружения CI, вне CI — git remote origin)")
	sha := fs.String("sha", ci.SHA, "коммит выпуска (по умолчанию из окружения CI, вне CI — HEAD рабочей копии)")
	dryRun := fs.Bool("dry-run", false, "показать, что будет создано, ничего не меняя на сервере")
	secondSkipped := fs.Bool("second-ci-skipped", false, "второй CI не проверялся: дописать в текст релиза и сводку «"+secondCINote+"»")
	summary := fs.String("summary", ciout.Dir+"/summary/release.md", "куда записать сводку Markdown")
	var fo forgeFlags
	fo.register(fs)
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *version == "" {
		fail(env, cmd, "укажите --version")
		return 2
	}
	if err := ciout.Remove(*summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	if *sha == "" {
		*sha = gitHead(ctx)
	}
	if *sha == "" {
		fail(env, cmd, "укажите --sha (нет ни окружения CI, ни git)")
		return 2
	}
	remote := remoteURL(ctx, *repoURL)
	if remote == "" {
		fail(env, cmd, "не задан адрес репозитория: укажите --repo-url")
		return 2
	}
	cl, ok := readFile(cmd, *changelog, env.Stderr)
	if !ok {
		return 2
	}

	// Повторная проверка тегов и CHANGELOG: пока шла проверка выпуска, параллельный выпуск мог
	// создать этот или больший тег. Прокси проверен до этого на том же коммите.
	tags, code := loadTags(ctx, env, cmd, ci, "", remote)
	if code != 0 {
		return code
	}
	problems, err := release.Check(release.CheckOptions{
		Version: *version, Today: *today, Changelog: cl, Tags: tags, RepoURL: hintURL(*repoURL, remote),
	})
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	if len(problems) > 0 {
		fail(env, cmd, "%s нельзя выпускать:\n- %s", *version, strings.Join(problems, "\n- "))
		return 1
	}
	notes, err := release.Notes(cl, *version)
	if err != nil {
		fail(env, cmd, "%v", err)
		return 1
	}

	if *secondSkipped {
		notes = strings.TrimRight(notes, "\n") + "\n\n" + secondCINote
	}

	if *dryRun {
		fmt.Fprintf(env.Stdout, "%s: dry-run: создал бы тег %s на %s и релиз %s с текстом:\n%s\n", cmd, *version, *sha, *version, notes)
		text := fmt.Sprintf("### Выпуск %s (dry-run)\n\nБыл бы создан тег %s на %s. Ничего не изменено.\n", *version, *version, *sha)
		if *secondSkipped {
			text += "\n" + secondCINote + "\n"
		}
		return writeSummary(env, cmd, *summary, text)
	}

	f, err := newForge(ci, env.Getenv, fo.options())
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	url, err := f.CreateRelease(ctx, *version, *sha, notes)
	if err != nil {
		fail(env, cmd, "не удалось создать релиз %s: %v", *version, err)
		return 1
	}
	// Контроль: тег указывает на проверенный коммит. Если тег появился между проверкой и созданием
	// релиза (вручную или чужим процессом), релиз висит на чужом коммите.
	r := gitremote.Remote{URL: remote, Auth: gitremote.Auth(ci, env.Getenv, remote), Run: gitRun}
	got, found, err := r.Commit(ctx, "refs/tags/"+*version)
	switch {
	case err != nil:
		fail(env, cmd, "релиз %s создан (%s), но тег не удалось прочитать: %v; проверьте вручную, что %s указывает на %s", *version, url, err, *version, *sha)
		return 1
	case !found:
		fail(env, cmd, "релиз %s создан (%s), но тега %s нет на сервере; проверьте вручную", *version, url, *version)
		return 1
	case got != *sha:
		fail(env, cmd, "тег %s указывает на %s, а не на проверенный %s: релиз %s создан на чужом теге. Нужны ручные действия: удалите релиз (тег, уже попавший в proxy.golang.org, не переиспользуйте) и выпустите следующую версию", *version, got, *sha, *version)
		return 1
	}
	fmt.Fprintf(env.Stdout, "%s: выпущен %s на %s: %s\n", cmd, *version, *sha, url)
	text := fmt.Sprintf("### Выпущен %s\n\nКоммит %s, релиз: %s\n", *version, *sha, url)
	if *secondSkipped {
		text += "\n" + secondCINote + "\n"
	}
	return writeSummary(env, cmd, *summary, text)
}

func writeSummary(env Env, cmd, path, text string) int {
	if err := ciout.WriteFile(path, []byte(text)); err != nil {
		fail(env, cmd, "сводка не записана: %v", err)
		return 2
	}
	return 0
}
