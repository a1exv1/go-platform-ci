package cli

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/versioncheck"
)

func runVersionCheck(ctx context.Context, args []string, env Env) int {
	ci := cienv.Detect(env.Getenv)
	fs := newFlags("version-check", env.Stderr)
	wfRef := fs.String("workflow-ref", "", "<репозиторий>/<файл адаптера>@<ref> вызванного адаптера, как job.workflow_ref (обязательно)")
	wfSHA := fs.String("workflow-sha", "", "коммит вызванного адаптера, как job.workflow_sha (обязательно)")
	var allowed listFlag
	fs.Var(&allowed, "allowed-repo", "адрес репозитория ci (https://<хост>/<путь>), повторяемый; по умолчанию — адрес сервера CI + репозиторий из --workflow-ref")
	caller := fs.String("caller-repo", ci.RepoURL(), "адрес репозитория потребителя (по умолчанию из окружения CI)")
	taskfile := fs.String("taskfile", "Taskfile.yml", "Taskfile.yml потребителя")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *wfRef == "" || *wfSHA == "" {
		fmt.Fprintln(env.Stderr, "version-check: укажите --workflow-ref и --workflow-sha")
		return 2
	}
	if len(allowed) == 0 {
		repo, ok := defaultCIRepo(*wfRef, ci.ServerURL)
		if !ok {
			fmt.Fprintln(env.Stderr, "version-check: не удалось вывести адрес репозитория ci: укажите --allowed-repo")
			return 2
		}
		allowed = append(allowed, repo)
	}
	tf, ok := readFile("version-check", *taskfile, env.Stderr)
	if !ok {
		return 2
	}
	msg, code := versioncheck.Check(ctx, versioncheck.Options{
		WorkflowRef: *wfRef, WorkflowSHA: *wfSHA, AllowedRepos: allowed, CallerRepoURL: *caller,
		Taskfile: tf, LsRemote: gitLsRemote,
	})
	w := env.Stdout
	if code != 0 {
		w = env.Stderr
	}
	fmt.Fprintf(w, "version-check: %s\n", msg)
	return code
}

// defaultCIRepo выводит адрес репозитория ci из --workflow-ref. Форма GitHub:
// <владелец>/<репо>/.github/workflows/<файл>@<ref> (хост — адрес сервера CI). Форма компонента GitLab:
// <хост>/<путь>/<компонент>@<ref> (хост — первый сегмент, путь — без последнего сегмента).
func defaultCIRepo(wfRef, serverURL string) (string, bool) {
	path, _, _ := strings.Cut(wfRef, "@")
	if repo, _, found := strings.Cut(path, "/.github/"); found {
		if serverURL == "" || repo == "" {
			return "", false
		}
		return strings.TrimRight(serverURL, "/") + "/" + repo, true
	}
	parts := strings.Split(path, "/")
	if len(parts) < 4 || !strings.Contains(parts[0], ".") {
		return "", false
	}
	return "https://" + strings.Join(parts[:len(parts)-1], "/"), true
}

func gitLsRemote(ctx context.Context, url string, refs ...string) (string, error) {
	//nolint:gosec // исполняемый файл фиксирован, адрес и ссылки — аргументы git, а не команда оболочки
	out, err := exec.CommandContext(ctx, "git", append([]string{"ls-remote", url}, refs...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote: %w", err)
	}
	return string(out), nil
}
