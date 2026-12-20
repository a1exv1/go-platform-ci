package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/forge"
	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/gomod"
	"github.com/a1exv1/go-platform-ci/internal/release"
)

// Подменяются в тестах.
var (
	// clockNow и sleepCtx — часы и пауза ожидания CI в release-check.
	clockNow = time.Now
	sleepCtx = func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}
	download = release.Download
	goEnv    = readGoEnv
	gitHead  = readGitHead
	gitRun   = gitremote.Git
	newForge = forge.New
)

// readGitHead — SHA HEAD рабочей копии или "", если это не git.
func readGitHead(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var privateVars = []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB"}

// readGoEnv — значения privateVars из go env: он учитывает и окружение, и файл go env -w.
func readGoEnv(ctx context.Context) map[string]string {
	//nolint:gosec // исполняемый файл и аргументы фиксированы
	out, err := exec.CommandContext(ctx, "go", append([]string{"env", "-json"}, privateVars...)...).Output()
	m := map[string]string{}
	if err == nil {
		_ = json.Unmarshal(out, &m)
	}
	return m
}

func runReleaseNotes(_ context.Context, args []string, env Env) int {
	fs := newFlags("release-notes", env.Stderr)
	version := fs.String("version", "", "версия vX.Y.Z или X.Y.Z (обязательно)")
	changelog := fs.String("changelog", "CHANGELOG.md", "путь к CHANGELOG")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *version == "" {
		fmt.Fprintln(env.Stderr, "release-notes: укажите --version")
		return 2
	}
	cl, ok := readFile("release-notes", *changelog, env.Stderr)
	if !ok {
		return 2
	}
	notes, err := release.Notes(cl, *version)
	if errors.Is(err, release.ErrNoSection) {
		fmt.Fprintf(env.Stderr, "release-notes: в CHANGELOG нет раздела ## [%s]\n", strings.TrimPrefix(*version, "v"))
		return 1
	}
	fmt.Fprintln(env.Stdout, notes)
	return 0
}

func runReleaseCheck(ctx context.Context, args []string, env Env) int {
	const cmd = "release-check"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	version := fs.String("version", "", "выпускаемая версия vX.Y.Z (обязательно)")
	changelog := fs.String("changelog", "CHANGELOG.md", "путь к CHANGELOG")
	today := fs.String("today", time.Now().UTC().Format(time.DateOnly), "дата выпуска YYYY-MM-DD (UTC)")
	tagsFile := fs.String("tags-file", "", "файл существующих тегов, по одному на строку; пусто — git ls-remote по --repo-url")
	repoURL := fs.String("repo-url", ci.RepoURL(), "адрес репозитория (по умолчанию из окружения CI, вне CI — git remote origin)")
	sha := fs.String("sha", ci.SHA, "проверяемый коммит (по умолчанию из окружения CI, вне CI — HEAD рабочей копии)")
	branch := fs.String("branch", "", "ветка выпуска: запуск на ней (в CI) и её SHA на сервере равен --sha; пусто — не проверять")
	ciWorkflow := fs.String("ci-workflow", "", "файл workflow CI: все его запуски по push в --branch на коммите успешны; пусто — не проверять")
	ciWait := fs.Duration("ci-wait", 10*time.Minute, "сколько ждать незавершённые запуски --ci-workflow (опрос каждые 20 с); 0 — не ждать")
	proxyCheck := fs.Bool("proxy-check", true, "проверить, что proxy.golang.org отдаёт модуль по SHA")
	goMod := fs.String("go-mod", "go.mod", "go.mod модуля")
	secondURL := fs.String("second-ci-url", "", "адрес проекта второго CI (зеркало на GitLab): пайплайн на --sha в --branch должен быть успешным; пусто — не проверять")
	secondForge := fs.String("second-ci-forge", "gitlab", "хостинг второго CI (поддержан gitlab)")
	secondAPI := fs.String("second-ci-api-url", "", "адрес API второго CI; для тестов, пусто — <сервер>/api/v4")
	var fo forgeFlags
	fo.register(fs)
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if !flagSet(fs, "version") {
		fail(env, cmd, "укажите --version")
		return 2
	}
	if *ciWorkflow != "" && *branch == "" {
		fail(env, cmd, "--ci-workflow требует --branch")
		return 2
	}
	if *ciWait < 0 {
		fail(env, cmd, "--ci-wait не может быть отрицательным: %s", *ciWait)
		return 2
	}
	if *secondURL != "" && *branch == "" {
		fail(env, cmd, "--second-ci-url требует --branch")
		return 2
	}
	if *secondForge != "gitlab" {
		fail(env, cmd, "--second-ci-forge: поддержан только gitlab, получено %q", *secondForge)
		return 2
	}
	cl, ok := readFile(cmd, *changelog, env.Stderr)
	if !ok {
		return 2
	}
	if *sha == "" {
		*sha = gitHead(ctx)
	}
	remote := ""
	if *tagsFile == "" || *branch != "" {
		if remote = remoteURL(ctx, *repoURL); remote == "" {
			fail(env, cmd, "не задан адрес репозитория: укажите --repo-url (или --tags-file)")
			return 2
		}
	}
	tags, code := loadTags(ctx, env, cmd, ci, *tagsFile, remote)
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

	if *branch != "" {
		if *sha == "" {
			fail(env, cmd, "для проверки ветки укажите --sha (нет ни окружения CI, ни git)")
			return 2
		}
		if ci.Host != "local" && (ci.Tag != "" || ci.IsPR || ci.Branch != *branch) {
			problems = append(problems, fmt.Sprintf("выпуск запускается только на ветке %s, а запущен на %s", *branch, describeRef(ci)))
		}
		r := gitremote.Remote{URL: remote, Auth: gitremote.Auth(ci, env.Getenv, remote), Run: gitRun}
		head, found, err := r.Commit(ctx, "refs/heads/"+*branch)
		switch {
		case err != nil:
			fail(env, cmd, "не удалось получить SHA ветки %s: %v", *branch, err)
			return 1
		case !found:
			problems = append(problems, fmt.Sprintf("ветки %s нет в %s", *branch, remote))
		case head != *sha:
			problems = append(problems, fmt.Sprintf("%s ушла вперёд: проверяется %s, а %s сейчас %s; запустите выпуск заново", *branch, *sha, *branch, head))
		}
	}

	if *ciWorkflow != "" {
		f, err := newForge(ci, env.Getenv, fo.options())
		if err != nil {
			fail(env, cmd, "%v", err)
			return 2
		}
		st, err := waitCI(ctx, env, cmd, f, *sha, *branch, *ciWorkflow, *ciWait)
		switch {
		case err != nil:
			fail(env, cmd, "не удалось получить статус CI %s: %v", *ciWorkflow, err)
			return 1
		case st.State == forge.StateNone:
			problems = append(problems, fmt.Sprintf("нет запуска %s по push в %s на %s за %s: дождитесь CI на %s и запустите выпуск заново", *ciWorkflow, *branch, *sha, *ciWait, *sha))
		case st.State == forge.StatePending:
			problems = append(problems, fmt.Sprintf("CI %s на %s не завершился за %s: дождитесь CI на %s: %s и запустите выпуск заново", *ciWorkflow, *sha, *ciWait, *sha, st.URL))
		case st.State != forge.StateSuccess:
			problems = append(problems, fmt.Sprintf("запуск %s на %s завершился неуспешно: %s", *ciWorkflow, *sha, st.URL))
		default:
			fmt.Fprintf(env.Stdout, "%s: CI %s на %s успешен (%s)\n", cmd, *ciWorkflow, *sha, st.URL)
		}
	}

	if *secondURL != "" {
		if *sha == "" {
			fail(env, cmd, "для проверки второго CI укажите --sha (нет ни окружения CI, ни git)")
			return 2
		}
		p, code := checkSecondCI(ctx, env, cmd, *secondURL, *secondAPI, *sha, *branch)
		if code != 0 {
			return code
		}
		problems = append(problems, p...)
	}

	// Приватный репозиторий: прокси его не видит, а запрос отправил бы путь модуля на публичные
	// серверы. Видимость неизвестна — отказ: без неё нельзя ни проверить, ни безопасно пропустить.
	if *proxyCheck && (ci.Host != "local" || *fo.kind != "") {
		vis, from, err := resolveVisibility(ctx, env, ci, fo.options())
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("видимость репозитория не определена (%v): проверку прокси нельзя ни выполнить, "+
				"ни пропустить; для приватного репозитория задайте proxy-check: false", err))
			*proxyCheck = false
		case vis != cienv.VisibilityPublic:
			fmt.Fprintf(env.Stdout, "%s: репозиторий %s (%s), проверка прокси пропущена: proxy.golang.org не видит "+
				"непубличные модули, путь модуля наружу не отправляется\n", cmd, vis, from)
			*proxyCheck = false
		}
	}
	if *proxyCheck {
		gm, ok := readFile(cmd, *goMod, env.Stderr)
		if !ok {
			return 2
		}
		module, err := gomod.ModulePath(gm)
		if err != nil {
			fail(env, cmd, "%s: %v", *goMod, err)
			return 2
		}
		if *sha == "" {
			fail(env, cmd, "для проверки прокси укажите --sha (нет ни окружения CI, ни git)")
			return 2
		}
		fromGo := goEnv(ctx)
		private := func(k string) string {
			if v := env.Getenv(k); v != "" {
				return v
			}
			return fromGo[k]
		}
		skipped, err := release.ProxyCheck(ctx, module, *sha, private, download)
		switch {
		case skipped:
			fmt.Fprintf(env.Stdout, "%s: %s под GOPRIVATE/GONOPROXY/GONOSUMDB, проверка прокси пропущена\n", cmd, module)
		case err != nil:
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		fail(env, cmd, "%s нельзя выпускать:\n- %s", *version, strings.Join(problems, "\n- "))
		return 1
	}
	fmt.Fprintf(env.Stdout, "%s: %s можно выпускать\n", cmd, *version)
	return 0
}

// checkSecondCI — пайплайн второго CI (проект на GitLab по адресу projectURL) на коммите sha в ветке
// branch. Проект публичный: запрос без токена, токены текущего CI не передаются.
func checkSecondCI(ctx context.Context, env Env, cmd, projectURL, apiURL, sha, branch string) ([]string, int) {
	server, project, ok := splitProjectURL(projectURL)
	if !ok {
		fail(env, cmd, "--second-ci-url %q: ожидается https://сервер/группа/проект", projectURL)
		return nil, 2
	}
	// Окружение собрано по адресу проекта; токены и API текущего CI скрыты.
	getenv := func(k string) string {
		switch k {
		case "GITLAB_TOKEN", "CI_JOB_TOKEN", "CI_API_V4_URL":
			return ""
		}
		return env.Getenv(k)
	}
	f, err := newForge(cienv.Env{Host: "gitlab", ServerURL: server, Repository: project}, getenv,
		forge.Options{Kind: "gitlab", APIURL: apiURL, AllowAnonymous: true})
	if err != nil {
		fail(env, cmd, "%v", err)
		return nil, 2
	}
	st, err := f.CIStatus(ctx, sha, branch, "")
	switch {
	case err != nil:
		return []string{fmt.Sprintf("не удалось получить статус второго CI %s: %v", projectURL, err)}, 0
	case st.State == forge.StateNone:
		return []string{fmt.Sprintf("во втором CI нет пайплайна на %s в %s: запустите самопроверку: glab ci run -R %s -b %s", sha, branch, project, branch)}, 0
	case st.State == forge.StateSuccess:
		fmt.Fprintf(env.Stdout, "%s: второй CI на %s успешен (%s)\n", cmd, sha, st.URL)
		return nil, 0
	case st.State == forge.StatePending:
		return []string{fmt.Sprintf("пайплайн второго CI на %s не завершён или ждёт ручного запуска (%s): дождитесь его и запустите выпуск заново", sha, st.URL)}, 0
	default:
		return []string{fmt.Sprintf("пайплайн второго CI на %s завершился неуспешно: %s; повторите упавшие задачи в этом пайплайне (Retry): учитываются все пайплайны на коммите, новый итог не исправит", sha, st.URL)}, 0
	}
}

// splitProjectURL разбирает https://сервер/группа/проект[.git] на адрес сервера и путь проекта.
func splitProjectURL(raw string) (server, project string, ok bool) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", "", false
	}
	project = strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !strings.Contains(project, "/") {
		return "", "", false
	}
	return u.Scheme + "://" + u.Host, project, true
}

// describeRef — где запущен CI, для сообщения об ошибке.
func describeRef(ci cienv.Env) string {
	switch {
	case ci.Tag != "":
		return "теге " + ci.Tag
	case ci.IsPR:
		return "PR/MR из " + ci.Branch
	case ci.Branch != "":
		return "ветке " + ci.Branch
	default:
		return "неизвестной ссылке"
	}
}

// loadTags — теги из файла или через git ls-remote по адресу remote.
func loadTags(ctx context.Context, env Env, cmd string, ci cienv.Env, tagsFile, remote string) ([]string, int) {
	if tagsFile != "" {
		b, ok := readFile(cmd, tagsFile, env.Stderr)
		if !ok {
			return nil, 2
		}
		return strings.Split(string(b), "\n"), 0
	}
	r := gitremote.Remote{URL: remote, Auth: gitremote.Auth(ci, env.Getenv, remote), Run: gitRun}
	tags, err := r.Tags(ctx)
	if err != nil {
		fail(env, cmd, "не удалось получить теги %s: %v", remote, err)
		return nil, 1
	}
	return tags, 0
}

// remoteURL — адрес для git ls-remote: --repo-url или, вне CI, адрес origin рабочей копии.
func remoteURL(ctx context.Context, repoURL string) string {
	if repoURL != "" {
		return repoURL
	}
	out, err := gitRun(ctx, nil, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// hintURL — адрес для подсказок CHANGELOG: https-адрес без .git.
func hintURL(repoURL, remote string) string {
	u := repoURL
	if u == "" {
		u = remote
	}
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return ""
	}
	return strings.TrimSuffix(u, ".git")
}

// ciPollInterval — интервал опроса статуса CI в release-check: 10 минут ожидания — 30 запросов к API,
// далеко от лимитов (GitHub: 1000 запросов в час на GITHUB_TOKEN; GitLab: от 2000 в минуту).
const ciPollInterval = 20 * time.Second

// waitCI опрашивает статус CI на коммите, пока запуски не завершены (или их ещё нет) и не прошло wait.
// Неуспешный запуск возвращается сразу, без ожидания остальных (forge.CIStatus сводит итог по всем).
func waitCI(ctx context.Context, env Env, cmd string, f forge.Forge, sha, branch, workflow string, wait time.Duration) (forge.Status, error) {
	deadline := clockNow().Add(wait)
	for {
		st, err := f.CIStatus(ctx, sha, branch, workflow)
		if err != nil {
			return st, fmt.Errorf("запрос к хостингу: %w", err)
		}
		if st.State != forge.StatePending && st.State != forge.StateNone {
			return st, nil
		}
		left := deadline.Sub(clockNow())
		if left <= 0 {
			return st, nil
		}
		fmt.Fprintf(env.Stdout, "%s: CI %s на %s ещё не завершён (%s), жду до %s\n", cmd, workflow, sha, st.URL, left.Round(time.Second))
		if err := sleepCtx(ctx, min(ciPollInterval, left)); err != nil {
			return st, fmt.Errorf("ожидание CI: %w", err)
		}
	}
}
