package cli

import (
	"context"
	"errors"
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
