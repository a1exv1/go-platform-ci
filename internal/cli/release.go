package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/gomod"
	"github.com/a1exv1/go-platform-ci/internal/release"
)

// download и goEnv подменяются в тестах.
var (
	download = release.Download
	goEnv    = readGoEnv
	gitHead  = readGitHead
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
	ci := cienv.Detect(env.Getenv)
	fs := newFlags("release-check", env.Stderr)
	version := fs.String("version", "", "выпускаемая версия vX.Y.Z (обязательно)")
	changelog := fs.String("changelog", "CHANGELOG.md", "путь к CHANGELOG")
	today := fs.String("today", time.Now().UTC().Format(time.DateOnly), "дата выпуска YYYY-MM-DD (UTC)")
	tagsFile := fs.String("tags-file", "", "файл существующих тегов, по одному на строку (обязательно)")
	repoURL := fs.String("repo-url", ci.RepoURL(), "адрес репозитория для подсказок (по умолчанию из окружения CI)")
	sha := fs.String("sha", ci.SHA, "проверяемый коммит (по умолчанию из окружения CI, вне CI — HEAD рабочей копии)")
	proxyCheck := fs.Bool("proxy-check", true, "проверить, что proxy.golang.org отдаёт модуль по SHA")
	goMod := fs.String("go-mod", "go.mod", "go.mod модуля")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if !flagSet(fs, "version") {
		fmt.Fprintln(env.Stderr, "release-check: укажите --version")
		return 2
	}
	if *tagsFile == "" {
		fmt.Fprintln(env.Stderr, "release-check: укажите --tags-file")
		return 2
	}
	cl, ok := readFile("release-check", *changelog, env.Stderr)
	if !ok {
		return 2
	}
	tags, ok := readFile("release-check", *tagsFile, env.Stderr)
	if !ok {
		return 2
	}
	problems, err := release.Check(release.CheckOptions{
		Version: *version, Today: *today, Changelog: cl, Tags: strings.Split(string(tags), "\n"), RepoURL: *repoURL,
	})
	if err != nil {
		fmt.Fprintf(env.Stderr, "release-check: %v\n", err)
		return 2
	}
	if *proxyCheck {
		gm, ok := readFile("release-check", *goMod, env.Stderr)
		if !ok {
			return 2
		}
		module, err := gomod.ModulePath(gm)
		if err != nil {
			fmt.Fprintf(env.Stderr, "release-check: %s: %v\n", *goMod, err)
			return 2
		}
		if *sha == "" {
			*sha = gitHead(ctx)
		}
		if *sha == "" {
			fmt.Fprintln(env.Stderr, "release-check: для проверки прокси укажите --sha (нет ни окружения CI, ни git)")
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
			fmt.Fprintf(env.Stdout, "release-check: %s под GOPRIVATE/GONOPROXY/GONOSUMDB, проверка прокси пропущена\n", module)
		case err != nil:
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		fmt.Fprintf(env.Stderr, "release-check: %s нельзя выпускать:\n- %s\n", *version, strings.Join(problems, "\n- "))
		return 1
	}
	fmt.Fprintf(env.Stdout, "release-check: %s можно выпускать\n", *version)
	return 0
}
