package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

	env := map[string]string{}
	for k, v := range ghMain {
		env[k] = v
	}
	for k, v := range map[string]string{
		"GH_TOKEN": "ghs_SECRET1", "GITLAB_TOKEN": "glpat-SECRET2", "CI_JOB_TOKEN": "SECRET3",
		"CI_REGISTRY_PASSWORD": "SECRET4", "GITHUB_SHA": "abc0123456",
	} {
		env[k] = v
	}

	digest := "sha256:" + strings.Repeat("c", 64)
	stubTool(t, "ghcr.io/o/r:main-abc0123@"+digest+"\n", nil)
	stubGit(t, &fakeGit{mainSHA: "abc0123456", tags: map[string]string{"v0.1.0": "x"}})
	stubForge(t, &fakeForge{status: forge.Status{State: forge.StateSuccess}})

	runs := []struct {
		name string
		args []string
	}{
		{"image", []string{"image", "--push", "--ko-version", "v0.19.2"}},
		{"release-publish", []string{
			"release-publish", "--dry-run", "--version", "v0.2.0", "--today", "2026-12-18",
			"--changelog", filepath.Join(d, "CHANGELOG.md"), "--summary", filepath.Join(out, "summary", "release.md"),
		}},
		{"platform-upgrade", []string{
			"platform-upgrade", "--file", filepath.Join(d, ".platform.yaml"), "--latest", "v0.2.0",
			"--env", filepath.Join(out, "platform-upgrade.env"), "--summary", filepath.Join(out, "summary", "platform-upgrade.md"),
		}},
		{"test-report", []string{
			"test-report", "--junit", filepath.Join(d, "junit.xml"), "--coverage", filepath.Join(d, "coverage.out"),
			"--cobertura", filepath.Join(out, "coverage.xml"), "--summary", filepath.Join(out, "summary", "test.md"),
			"--exit-code", "0", "--go-mod", filepath.Join(d, "go.mod.m"), "--title", "test",
		}},
	}
	for _, r := range runs {
		if code, so, se := run(t, env, r.args...); code != 0 {
			t.Fatalf("%s: код %d: %s %s", r.name, code, so, se)
		}
	}

	// Неудачный вход в реестр: вывод ko повторяет пароль, но не должен никуда попасть.
	stubLogin(t, "denied SECRET4 Authorization: PRIVATE-TOKEN JOB-TOKEN\n", errors.New("exit status 1"))
	glEnv := map[string]string{}
	for k, v := range env {
		glEnv[k] = v
	}
	glEnv["GITLAB_CI"], glEnv["CI_REGISTRY"], glEnv["CI_REGISTRY_USER"] = "true", "registry.example.com", "gitlab-ci-token"
	if code, _, _ := run(t, glEnv, "registry-login", "--ko-version", "v0.19.2"); code == 0 {
		t.Fatal("registry-login: ожидалась ошибка")
	}

	forbidden := []string{"SECRET", "Authorization", "PRIVATE-TOKEN", "JOB-TOKEN"}
	var files []string
	err := filepath.WalkDir(out, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		files = append(files, filepath.ToSlash(rel))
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
	slices.Sort(files)
	want := []string{
		"coverage.xml", "image.env", "platform-upgrade.env",
		"summary/image.md", "summary/platform-upgrade.md", "summary/release.md", "summary/test.md",
	}
	if !slices.Equal(files, want) {
		t.Fatalf("файлы .ci-out: %q, want %q", files, want)
	}
}
