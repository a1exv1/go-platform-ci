package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/forge"
)

// fakeGit — git ls-remote: ветка main на mainSHA, теги из tags (тег → SHA); ошибка, если err.
type fakeGit struct {
	mainSHA string
	tags    map[string]string
	err     error
	calls   [][]string
}

func (f *fakeGit) run(_ context.Context, _ []string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}
	if args[0] == "remote" {
		return []byte("https://github.com/o/r.git\n"), nil
	}
	var b strings.Builder
	if f.mainSHA != "" {
		b.WriteString(f.mainSHA + "\trefs/heads/main\n")
	}
	for t, s := range f.tags {
		b.WriteString(s + "\trefs/tags/" + t + "\n")
	}
	return []byte(b.String()), nil
}

func stubGit(t *testing.T, g *fakeGit) {
	t.Helper()
	old := gitRun
	gitRun = g.run
	t.Cleanup(func() { gitRun = old })
}

type fakeForge struct {
	status   forge.Status
	err      error
	created  []string
	onCreate func()
}

func (f *fakeForge) CIStatus(context.Context, string, string, string) (forge.Status, error) {
	return f.status, f.err
}

func (f *fakeForge) CreateRelease(_ context.Context, tag, sha, notes string) (string, error) {
	f.created = append(f.created, tag+"@"+sha+"\n"+notes)
	if f.onCreate != nil {
		f.onCreate()
	}
	return "https://github.com/o/r/releases/tag/" + tag, f.err
}

func stubForge(t *testing.T, f *fakeForge) {
	t.Helper()
	old := newForge
	newForge = func(cienv.Env, func(string) string, forge.Options) (forge.Forge, error) { return f, nil }
	t.Cleanup(func() { newForge = old })
}

var ghMain = map[string]string{
	"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r",
	"GITHUB_REF_TYPE": "branch", "GITHUB_REF_NAME": "main", "GITHUB_SHA": "abc", "GITHUB_EVENT_NAME": "workflow_dispatch",
}

func checkArgs(d string, extra ...string) []string {
	return append([]string{
		"release-check", "--version", "v0.2.0", "--today", "2026-12-18",
		"--changelog", filepath.Join(d, "CHANGELOG.md"), "--go-mod", filepath.Join(d, "go.mod"),
		"--proxy-check=false", "--branch", "main", "--ci-workflow", "ci.yml",
	}, extra...)
}

func TestReleaseCheckBranchAndCI(t *testing.T) {
	cases := []struct {
		name   string
		env    map[string]string
		git    fakeGit
		status forge.Status
		code   int
		want   string
	}{
		{"всё хорошо", ghMain, fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}, forge.Status{State: forge.StateSuccess, URL: "u"}, 0, "можно выпускать"},
		{"запуск не на main", with(ghMain, "GITHUB_REF_NAME", "feat"), fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateSuccess}, 1, "только на ветке main"},
		{"запуск на теге", with(with(ghMain, "GITHUB_REF_TYPE", "tag"), "GITHUB_REF_NAME", "v0.1.0"), fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateSuccess}, 1, "теге v0.1.0"},
		{"main ушла вперёд", ghMain, fakeGit{mainSHA: "def"}, forge.Status{State: forge.StateSuccess}, 1, "ушла вперёд"},
		{"CI не запускался", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateNone}, 1, "нет запуска ci.yml"},
		{"CI идёт", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StatePending, URL: "u"}, 1, "ещё не завершён"},
		{"CI красный", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateFailure, URL: "u"}, 1, "неуспешно"},
		{"тег уже есть", ghMain, fakeGit{mainSHA: "abc", tags: map[string]string{"v0.2.0": "abc"}}, forge.Status{State: forge.StateSuccess}, 1, "уже есть"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := releaseDir(t)
			g := c.git
			stubGit(t, &g)
			stubForge(t, &fakeForge{status: c.status})
			code, stdout, stderr := run(t, c.env, checkArgs(d)...)
			if code != c.code || !strings.Contains(stdout+stderr, c.want) {
				t.Fatalf("код %d, want %d; stdout %q; stderr %q", code, c.code, stdout, stderr)
			}
			if c.code != 0 && !strings.Contains(stdout, "::error title=release-check::") {
				t.Fatalf("нет аннотации GitHub: %q", stdout)
			}
		})
	}
}

func TestReleaseCheckGitError(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{err: errors.New("could not read Username")})
	stubForge(t, &fakeForge{})
	if code, _, stderr := run(t, ghMain, checkArgs(d)...); code != 1 || !strings.Contains(stderr, "теги") {
		t.Fatalf("код %d, %q", code, stderr)
	}
}

func with(m map[string]string, k, v string) map[string]string {
	c := map[string]string{}
	for a, b := range m {
		c[a] = b
	}
	c[k] = v
	return c
}

func publishArgs(d string, extra ...string) []string {
	return append([]string{
		"release-publish", "--version", "v0.2.0", "--today", "2026-12-18",
		"--changelog", filepath.Join(d, "CHANGELOG.md"), "--summary", filepath.Join(d, "out", "summary", "release.md"),
	}, extra...)
}

func TestReleasePublish(t *testing.T) {
	d := releaseDir(t)
	g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
	stubGit(t, g)
	f := &fakeForge{onCreate: func() { g.tags["v0.2.0"] = "abc" }}
	stubForge(t, f)
	code, stdout, stderr := run(t, ghMain, publishArgs(d)...)
	if code != 0 || len(f.created) != 1 || !strings.HasPrefix(f.created[0], "v0.2.0@abc\n### Добавлено") {
		t.Fatalf("код %d, создано %q, stdout %q, stderr %q", code, f.created, stdout, stderr)
	}
	if s, _ := os.ReadFile(filepath.Join(d, "out", "summary", "release.md")); !strings.Contains(string(s), "Выпущен v0.2.0") {
		t.Fatalf("сводка %q", s)
	}
}

func TestReleasePublishDryRun(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}})
	f := &fakeForge{}
	stubForge(t, f)
	code, stdout, _ := run(t, ghMain, publishArgs(d, "--dry-run")...)
	if code != 0 || len(f.created) != 0 || !strings.Contains(stdout, "dry-run: создал бы тег v0.2.0 на abc") || !strings.Contains(stdout, "### Добавлено") {
		t.Fatalf("код %d, создано %q, stdout %q", code, f.created, stdout)
	}
}

func TestReleasePublishForeignTag(t *testing.T) {
	d := releaseDir(t)
	g := &fakeGit{tags: map[string]string{"v0.1.0": "x"}}
	stubGit(t, g)
	stubForge(t, &fakeForge{onCreate: func() { g.tags["v0.2.0"] = "zzz" }})
	code, _, stderr := run(t, ghMain, publishArgs(d)...)
	if code != 1 || !strings.Contains(stderr, "ручные действия") {
		t.Fatalf("код %d, %q", code, stderr)
	}
}

func TestReleasePublishRechecksTags(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{tags: map[string]string{"v0.3.0": "x"}})
	f := &fakeForge{}
	stubForge(t, f)
	code, _, stderr := run(t, ghMain, publishArgs(d)...)
	if code != 1 || len(f.created) != 0 || !strings.Contains(stderr, "не больше последнего тега") {
		t.Fatalf("код %d, создано %q, %q", code, f.created, stderr)
	}
}

func TestReleasePublishCreateFails(t *testing.T) {
	d := releaseDir(t)
	stubGit(t, &fakeGit{tags: map[string]string{"v0.1.0": "x"}})
	stubForge(t, &fakeForge{err: errors.New("HTTP 403: forbidden")})
	if code, _, stderr := run(t, ghMain, publishArgs(d)...); code != 1 || !strings.Contains(stderr, "не удалось создать релиз") {
		t.Fatalf("код %d, %q", code, stderr)
	}
}

func TestReleasePublishSecondCISkipped(t *testing.T) {
	const note = "Адаптер GitLab в этой версии не проверен."
	for _, skipped := range []bool{true, false} {
		d := releaseDir(t)
		stubGit(t, &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}})
		stubForge(t, &fakeForge{})
		extra := []string{"--dry-run"}
		if skipped {
			extra = append(extra, "--second-ci-skipped")
		}
		code, stdout, stderr := run(t, ghMain, publishArgs(d, extra...)...)
		if code != 0 {
			t.Fatalf("код %d, stderr %q", code, stderr)
		}
		s, _ := os.ReadFile(filepath.Join(d, "out", "summary", "release.md"))
		if got := strings.Contains(stdout, note); got != skipped {
			t.Fatalf("skipped=%v: строка в тексте релиза: %v, stdout %q", skipped, got, stdout)
		}
		if got := strings.Contains(string(s), note); got != skipped {
			t.Fatalf("skipped=%v: строка в сводке: %v, сводка %q", skipped, got, s)
		}
	}
}

func TestReleasePublishSecondCISkippedCreated(t *testing.T) {
	d := releaseDir(t)
	g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
	stubGit(t, g)
	f := &fakeForge{onCreate: func() { g.tags["v0.2.0"] = "abc" }}
	stubForge(t, f)
	code, _, stderr := run(t, ghMain, publishArgs(d, "--second-ci-skipped")...)
	if code != 0 || len(f.created) != 1 {
		t.Fatalf("код %d, создано %q, stderr %q", code, f.created, stderr)
	}
	if !strings.HasSuffix(f.created[0], "\n\nАдаптер GitLab в этой версии не проверен.") || strings.Contains(f.created[0], "\n\n\n") {
		t.Fatalf("текст релиза: %q", f.created[0])
	}
}
