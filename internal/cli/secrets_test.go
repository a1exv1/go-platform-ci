package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a1exv1/go-platform-ci/internal/forge"
)

// TestCIOutHasNoSecrets: каталог .ci-out/ грузится публичным артефактом, поэтому ни токены,
// ни заголовки запросов не должны попасть в файлы подкоманд, даже при ошибках.
func TestCIOutHasNoSecrets(t *testing.T) {
	d := releaseDir(t)
	if err := os.MkdirAll(filepath.Join(d, "cmd", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, d, ".platform.yaml", "template: v0.1.0\n")
	write(t, d, "junit.xml", `<testsuites tests="1" failures="0" errors="0"></testsuites>`)
	write(t, d, "coverage.out", "mode: set\nexample.com/m/a/a.go:1.1,2.2 2 1\n")
	write(t, d, "go.mod.m", "module example.com/m\n")
	chdir(t, d)
	out := filepath.Join(d, ".ci-out")

	env := with(with(with(with(with(ghMain, "GH_TOKEN", "ghs_SECRET1"), "GITLAB_TOKEN", "glpat-SECRET2"),
		"CI_JOB_TOKEN", "SECRET3"), "CI_REGISTRY_PASSWORD", "SECRET4"), "GITHUB_SHA", "abc0123456")

	digest := "sha256:" + strings.Repeat("c", 64)
	stubTool(t, "ghcr.io/o/r:main-abc0123@"+digest+"\n", nil)
	if code, so, se := run(t, env, "image", "--push", "--ko-version", "v0.19.2"); code != 0 {
		t.Fatalf("image: код %d: %s %s", code, so, se)
	}

	stubGit(t, &fakeGit{mainSHA: "abc0123456", tags: map[string]string{"v0.1.0": "x"}})
	stubForge(t, &fakeForge{status: forge.Status{State: forge.StateSuccess}})
	args := []string{
		"release-publish", "--dry-run", "--version", "v0.2.0", "--today", "2026-12-18",
		"--changelog", filepath.Join(d, "CHANGELOG.md"), "--summary", filepath.Join(out, "summary", "release.md"),
	}
	if code, so, se := run(t, env, args...); code != 0 {
		t.Fatalf("release-publish: код %d: %s %s", code, so, se)
	}

	if code, so, se := run(t, env, "platform-upgrade", "--file", filepath.Join(d, ".platform.yaml"), "--latest", "v0.2.0",
		"--env", filepath.Join(out, "platform-upgrade.env"), "--summary", filepath.Join(out, "summary", "platform-upgrade.md")); code != 0 {
		t.Fatalf("platform-upgrade: код %d: %s %s", code, so, se)
	}

	if code, so, se := run(t, env, "test-report", "--junit", filepath.Join(d, "junit.xml"), "--coverage", filepath.Join(d, "coverage.out"),
		"--cobertura", filepath.Join(out, "coverage.xml"), "--summary", filepath.Join(out, "summary", "test.md"),
		"--exit-code", "0", "--go-mod", filepath.Join(d, "go.mod.m"), "--title", "test"); code != 0 {
		t.Fatalf("test-report: код %d: %s %s", code, so, se)
	}

	// Неудачный вход в реестр: вывод ko повторяет пароль, но не должен никуда попасть.
	stubLogin(t, "denied SECRET4 Authorization: PRIVATE-TOKEN JOB-TOKEN\n", errors.New("exit status 1"))
	glEnv := with(with(with(env, "GITLAB_CI", "true"), "CI_REGISTRY", "registry.example.com"), "CI_REGISTRY_USER", "gitlab-ci-token")
	if code, _, _ := run(t, glEnv, "registry-login", "--ko-version", "v0.19.2"); code == 0 {
		t.Fatal("registry-login: ожидалась ошибка")
	}

	forbidden := []string{"SECRET", "Authorization", "PRIVATE-TOKEN", "JOB-TOKEN"}
	files := 0
	err := filepath.WalkDir(out, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, f := range forbidden {
			if strings.Contains(string(b), f) {
				t.Errorf("%s содержит %q", p, f)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 5 {
		t.Fatalf("записано файлов: %d, ожидалось не меньше 5 — тест ничего не доказывает", files)
	}
}
