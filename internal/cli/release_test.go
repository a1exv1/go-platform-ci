package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseDir — каталог с CHANGELOG (корректным для v0.2.0 на 2026-12-18), tags.txt и go.mod.
func releaseDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	cl, err := os.ReadFile("../release/testdata/changelog-release.md")
	if err != nil {
		t.Fatal(err)
	}
	write(t, d, "CHANGELOG.md", string(cl))
	write(t, d, "tags.txt", "v0.1.0\n")
	write(t, d, "go.mod", "module github.com/a1exv1/go-platform-ci\n\ngo 1.26.0\n")
	return d
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stubDownload(t *testing.T, err error) *[]string {
	t.Helper()
	var calls []string
	old := download
	download = func(_ context.Context, m, s string) error { calls = append(calls, m+"@"+s); return err }
	t.Cleanup(func() { download = old })
	return &calls
}

func releaseArgs(d string, extra ...string) []string {
	return append([]string{
		"release-check", "--version", "v0.2.0", "--today", "2026-12-18",
		"--changelog", filepath.Join(d, "CHANGELOG.md"), "--tags-file", filepath.Join(d, "tags.txt"),
		"--go-mod", filepath.Join(d, "go.mod"), "--sha", "abc",
	}, extra...)
}

func TestReleaseCheckOK(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	code, stdout, stderr := run(t, nil, releaseArgs(d)...)
	if code != 0 || !strings.Contains(stdout, "можно выпускать") {
		t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(*calls) != 1 || (*calls)[0] != "github.com/a1exv1/go-platform-ci@abc" {
		t.Fatalf("загрузка: %q", *calls)
	}
}

func TestReleaseCheckProxyFails(t *testing.T) {
	d := releaseDir(t)
	stubDownload(t, errors.New("404 Not Found"))
	code, _, stderr := run(t, nil, releaseArgs(d)...)
	if code != 1 || !strings.Contains(stderr, "proxy.golang.org") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}

func TestReleaseCheckPrivateSkipsProxy(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	code, stdout, _ := run(t, map[string]string{"GOPRIVATE": "github.com/a1exv1"}, releaseArgs(d)...)
	if code != 0 || len(*calls) != 0 || !strings.Contains(stdout, "пропущена") {
		t.Fatalf("код %d, вызовы %q, stdout %q", code, *calls, stdout)
	}
}

func TestReleaseCheckProxyDisabled(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	code, _, _ := run(t, nil, releaseArgs(d, "--proxy-check=false")...)
	if code != 0 || len(*calls) != 0 {
		t.Fatalf("код %d, вызовы %q", code, *calls)
	}
}

func TestReleaseCheckRepoURLFromEnv(t *testing.T) {
	d := releaseDir(t)
	write(t, d, "CHANGELOG.md", "# Changelog\n\n## [0.2.0] - 2026-12-18\n\n- x\n")
	stubDownload(t, nil)
	code, _, stderr := run(t, map[string]string{"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.com", "CI_PROJECT_PATH": "g/p"}, releaseArgs(d)...)
	if code != 1 || !strings.Contains(stderr, "https://gitlab.com/g/p/") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}

func TestReleaseCheckBadInput(t *testing.T) {
	d := releaseDir(t)
	stubDownload(t, nil)
	write(t, d, "nomod.mod", "go 1.26\n")
	tests := []struct {
		name string
		args []string
	}{
		{"нет --version", []string{"release-check", "--tags-file", filepath.Join(d, "tags.txt")}},
		{"--ci-workflow без --branch", releaseArgs(d, "--ci-workflow", "ci.yml")},
		{"нет файла CHANGELOG", releaseArgs(d, "--changelog", filepath.Join(d, "missing.md"))},
		{"нет файла тегов", releaseArgs(d, "--tags-file", filepath.Join(d, "missing.txt"))},
		{"дата не YYYY-MM-DD", releaseArgs(d, "--today", "18.12.2026")},
		{"go.mod без module", releaseArgs(d, "--go-mod", filepath.Join(d, "nomod.mod"))},
		{"лишний аргумент", releaseArgs(d, "extra")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code, _, stderr := run(t, nil, tt.args...); code != 2 {
				t.Fatalf("код %d, stderr %q", code, stderr)
			}
		})
	}
}

func TestReleaseNotes(t *testing.T) {
	d := releaseDir(t)
	code, stdout, _ := run(t, nil, "release-notes", "--version", "v0.2.0", "--changelog", filepath.Join(d, "CHANGELOG.md"))
	if code != 0 || !strings.HasPrefix(stdout, "### Добавлено") {
		t.Fatalf("код %d, stdout %q", code, stdout)
	}
	if code, _, _ := run(t, nil, "release-notes", "--version", "v0.3.0", "--changelog", filepath.Join(d, "CHANGELOG.md")); code != 1 {
		t.Fatalf("нет раздела: код %d", code)
	}
	if code, _, _ := run(t, nil, "release-notes", "--changelog", filepath.Join(d, "CHANGELOG.md")); code != 2 {
		t.Fatalf("нет --version: код %d", code)
	}
}

// GOPRIVATE из файла go env (go env -w) тоже исключает запрос к прокси.
func TestReleaseCheckPrivateFromGoEnvFile(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	old := goEnv
	goEnv = func(context.Context) map[string]string { return map[string]string{"GOPRIVATE": "github.com/a1exv1/*"} }
	t.Cleanup(func() { goEnv = old })
	code, stdout, _ := run(t, nil, releaseArgs(d)...)
	if code != 0 || len(*calls) != 0 || !strings.Contains(stdout, "пропущена") {
		t.Fatalf("код %d, вызовы %q, stdout %q", code, *calls, stdout)
	}
}

// Вне CI SHA по умолчанию — HEAD рабочей копии.
func TestReleaseCheckSHAFromGit(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	old := gitHead
	gitHead = func(context.Context) string { return "deadbeef" }
	t.Cleanup(func() { gitHead = old })
	args := releaseArgs(d)
	args = args[:len(args)-2] // без --sha
	code, _, stderr := run(t, nil, args...)
	if code != 0 || len(*calls) != 1 || !strings.HasSuffix((*calls)[0], "@deadbeef") {
		t.Fatalf("код %d, вызовы %q, stderr %q", code, *calls, stderr)
	}
}

// branchArgs — release-check с проверкой ветки main, без проверки CI основного хостинга.
func branchArgs(d string, extra ...string) []string {
	return append([]string{
		"release-check", "--version", "v0.2.0", "--today", "2026-12-18",
		"--changelog", filepath.Join(d, "CHANGELOG.md"), "--go-mod", filepath.Join(d, "go.mod"),
		"--proxy-check=false", "--branch", "main",
	}, extra...)
}

var glMain = map[string]string{
	"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.com", "CI_PROJECT_PATH": "g/p",
	"CI_COMMIT_BRANCH": "main", "CI_COMMIT_SHA": "abc", "CI_PIPELINE_SOURCE": "web",
}

// Ветка ушла вперёд — и при запуске из GitLab-окружения.
func TestReleaseCheckStaleBranch(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{mainSHA: "def", tags: map[string]string{"v0.1.0": "x"}})
	code, _, stderr := run(t, glMain, branchArgs(d)...)
	if code != 1 || !strings.Contains(stderr, "main ушла вперёд") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}

func TestReleaseCheckSecondCI(t *testing.T) {
	const projectURL = "https://gitlab.com/a1exv1/go-platform-ci"
	cases := []struct {
		name string
		body string
		code int
		want string
	}{
		{"успех", `[{"status":"success","web_url":"https://gitlab.com/p/-/pipelines/1"}]`, 0, "второй CI на abc успешен"},
		{"упал", `[{"status":"failed","web_url":"https://gitlab.com/p/-/pipelines/2"}]`, 1, "https://gitlab.com/p/-/pipelines/2"},
		// Учитываются все пайплайны на коммите: упавший не перекрывается более новым успешным.
		{"упал, новый успешен", `[{"status":"success","web_url":"https://gitlab.com/p/-/pipelines/5"},{"status":"failed","web_url":"https://gitlab.com/p/-/pipelines/2"}]`, 1, "pipelines/2; повторите упавшие задачи в этом пайплайне (Retry)"},
		{"ручной запуск", `[{"status":"manual","web_url":"https://gitlab.com/p/-/pipelines/3"}]`, 1, "https://gitlab.com/p/-/pipelines/3"},
		{"отменён", `[{"status":"canceled","web_url":"https://gitlab.com/p/-/pipelines/4"}]`, 1, "https://gitlab.com/p/-/pipelines/4"},
		{"нет пайплайна", `[]`, 1, "glab ci run -R a1exv1/go-platform-ci -b main"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotPath, gotAuth string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth = r.URL.RawPath, r.Header.Get("PRIVATE-TOKEN")+r.Header.Get("JOB-TOKEN")+r.Header.Get("Authorization")
				fmt.Fprint(w, c.body)
			}))
			defer srv.Close()
			d := releaseDir(t)
			stubGit(t, &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}})
			args := branchArgs(d, "--second-ci-url", projectURL, "--second-ci-api-url", srv.URL)
			env := with(with(glMain, "CI_JOB_TOKEN", "job-secret"), "GITLAB_TOKEN", "pat-secret")
			code, stdout, stderr := run(t, env, args...)
			if code != c.code || !strings.Contains(stdout+stderr, c.want) {
				t.Fatalf("код %d, want %d; stdout %q; stderr %q", code, c.code, stdout, stderr)
			}
			if gotAuth != "" {
				t.Fatalf("второй CI получил токен: %q", gotAuth)
			}
			if !strings.Contains(gotPath, "a1exv1%2Fgo-platform-ci") {
				t.Fatalf("путь запроса %q", gotPath)
			}
		})
	}
}

// Ошибка запроса ко второму CI не скрывает прочие проблемы.
func TestReleaseCheckSecondCIRequestError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	d := releaseDir(t)
	stubGit(t, &fakeGit{mainSHA: "def", tags: map[string]string{"v0.1.0": "x"}})
	code, _, stderr := run(t, glMain, branchArgs(d, "--second-ci-url", "https://gitlab.com/g/p", "--second-ci-api-url", srv.URL)...)
	if code != 1 || !strings.Contains(stderr, "main ушла вперёд") || !strings.Contains(stderr, "не удалось получить статус второго CI") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}

func TestReleaseCheckSecondCIBadInput(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{mainSHA: "abc"})
	base := branchArgs(d)
	for name, extra := range map[string][]string{
		"адрес без проекта": {"--second-ci-url", "https://gitlab.com", "--sha", "abc"},
		"не gitlab":         {"--second-ci-url", "https://gitlab.com/g/p", "--second-ci-forge", "github", "--sha", "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, stderr := run(t, nil, append(append([]string{}, base...), extra...)...); code != 2 {
				t.Fatalf("код %d, stderr %q", code, stderr)
			}
		})
	}
	noBranch := releaseArgs(d, "--second-ci-url", "https://gitlab.com/g/p")
	if code, _, stderr := run(t, nil, noBranch...); code != 2 || !strings.Contains(stderr, "--branch") {
		t.Fatalf("без --branch: код %d, stderr %q", code, stderr)
	}
}
