package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	status forge.Status
	// statuses — ответы CIStatus по очереди (последний повторяется); пусто — status.
	statuses []forge.Status
	calls    int
	err      error
	created  []string
	assets   [][]forge.Asset
	onCreate func()
	// visibility — ответ Visibility (пусто — public), visErr — его ошибка.
	visibility string
	visErr     error
	visCalls   int
}

func (f *fakeForge) CIStatus(context.Context, string, string, string) (forge.Status, error) {
	f.calls++
	if len(f.statuses) > 0 {
		return f.statuses[min(f.calls, len(f.statuses))-1], f.err
	}
	return f.status, f.err
}

// stubClock подменяет часы и паузу ожидания CI: пауза сдвигает часы, а не спит. Возвращает число пауз.
func stubClock(t *testing.T) *int {
	t.Helper()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	sleeps := 0
	oldNow, oldSleep := clockNow, sleepCtx
	clockNow = func() time.Time { return now }
	sleepCtx = func(_ context.Context, d time.Duration) error {
		sleeps++
		now = now.Add(d)
		return nil
	}
	t.Cleanup(func() { clockNow, sleepCtx = oldNow, oldSleep })
	return &sleeps
}

func (f *fakeForge) CreateRelease(_ context.Context, tag, sha, notes string, assets []forge.Asset) (string, error) {
	f.created = append(f.created, tag+"@"+sha+"\n"+notes)
	f.assets = append(f.assets, assets)
	if f.onCreate != nil {
		f.onCreate()
	}
	return "https://github.com/o/r/releases/tag/" + tag, f.err
}

func (f *fakeForge) Visibility(context.Context) (string, error) {
	f.visCalls++
	if f.visibility == "" {
		return "public", f.visErr
	}
	return f.visibility, f.visErr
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
		{"CI не запускался", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateNone}, 1, "нет запуска ci.yml по push в main на abc за 10m0s: дождитесь CI на abc"},
		{"CI идёт", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StatePending, URL: "u"}, 1, "CI ci.yml на abc не завершился за 10m0s: дождитесь CI на abc: u"},
		{"CI красный", ghMain, fakeGit{mainSHA: "abc"}, forge.Status{State: forge.StateFailure, URL: "u"}, 1, "неуспешно"},
		{"тег уже есть", ghMain, fakeGit{mainSHA: "abc", tags: map[string]string{"v0.2.0": "abc"}}, forge.Status{State: forge.StateSuccess}, 1, "уже есть"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := releaseDir(t)
			g := c.git
			stubGit(t, &g)
			stubForge(t, &fakeForge{status: c.status})
			stubClock(t)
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

// Ожидание CI: опрос каждые 20 с до --ci-wait; неуспешный прогон — отказ сразу; 0 — без ожидания.
func TestReleaseCheckCIWait(t *testing.T) {
	pending := forge.Status{State: forge.StatePending, URL: "u"}
	cases := []struct {
		name     string
		args     []string
		statuses []forge.Status
		code     int
		calls    int
		want     string
	}{
		{"дождались успеха", nil, []forge.Status{{State: forge.StateNone}, pending, pending, {State: forge.StateSuccess, URL: "u"}}, 0, 4, "успешен"},
		{"провал во время ожидания — сразу", nil, []forge.Status{pending, {State: forge.StateFailure, URL: "f"}}, 1, 2, "завершился неуспешно: f"},
		{"истекло", []string{"--ci-wait", "1m"}, []forge.Status{pending}, 1, 4, "не завершился за 1m0s: дождитесь CI на abc: u"},
		{"без ожидания", []string{"--ci-wait", "0"}, []forge.Status{pending}, 1, 1, "дождитесь CI на abc: u"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := releaseDir(t)
			stubGit(t, &fakeGit{mainSHA: "abc"})
			f := &fakeForge{statuses: c.statuses}
			stubForge(t, f)
			sleeps := stubClock(t)
			code, stdout, stderr := run(t, ghMain, checkArgs(d, c.args...)...)
			if code != c.code || !strings.Contains(stdout+stderr, c.want) || f.calls != c.calls || *sleeps != c.calls-1 {
				t.Fatalf("код %d (want %d), запросов %d (want %d), пауз %d; stdout %q; stderr %q", code, c.code, f.calls, c.calls, *sleeps, stdout, stderr)
			}
		})
	}
	t.Run("отрицательное --ci-wait — ошибка аргументов", func(t *testing.T) {
		d := releaseDir(t)
		stubGit(t, &fakeGit{mainSHA: "abc"})
		stubForge(t, &fakeForge{})
		if code, _, _ := run(t, ghMain, checkArgs(d, "--ci-wait", "-1s")...); code != 2 {
			t.Fatalf("код %d", code)
		}
	})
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

func sha256hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// assetsDir — каталог вложений: файлы files и checksums.txt с суммами sums (имя → строка файла сумм).
func assetsDir(t *testing.T, files map[string]string, sums string) string {
	t.Helper()
	d := t.TempDir()
	for name, body := range files {
		write(t, d, name, body)
	}
	if sums != "" {
		write(t, d, "checksums.txt", sums)
	}
	return d
}

func TestPublishAssetsDir(t *testing.T) {
	files := map[string]string{"tool_linux_amd64": "linux", "tool_darwin_arm64": "darwin"}
	good := sha256hex("darwin") + "  tool_darwin_arm64\n" + sha256hex("linux") + "  tool_linux_amd64\n"

	bad := []struct {
		name  string
		files map[string]string
		sums  string
		sub   bool
		want  string
	}{
		{"нет checksums.txt", files, "", false, "нет checksums.txt"},
		{"файл не покрыт", files, sha256hex("linux") + "  tool_linux_amd64\n", false, "tool_darwin_arm64: нет строки"},
		{"сумма не сходится", files, sha256hex("darwin") + "  tool_darwin_arm64\n" + sha256hex("other") + "  tool_linux_amd64\n", false, "tool_linux_amd64: sha256"},
		{"лишняя строка", files, good + sha256hex("x") + "  gone\n", false, "gone: строка есть, файла нет"},
		{"повтор", files, good + sha256hex("linux") + "  tool_linux_amd64\n", false, "повторяется"},
		{"не формат sha256sum", files, good + "zzz tool\n", false, "не в формате sha256sum"},
		{"подкаталог", files, good, true, "подкаталог"},
		{"только суммы", map[string]string{"checksums.txt": ""}, "", false, "кроме checksums.txt"},
		{"суммы для самого себя", files, good + sha256hex("x") + "  checksums.txt\n", false, "строку для самого себя"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			d := releaseDir(t)
			stubGit(t, &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}})
			f := &fakeForge{}
			stubForge(t, f)
			dir := assetsDir(t, c.files, c.sums)
			if c.sub {
				if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, extra := range [][]string{nil, {"--dry-run"}} {
				code, _, stderr := run(t, ghMain, publishArgs(d, append([]string{"--assets-dir", dir}, extra...)...)...)
				if code != 2 || len(f.created) != 0 || !strings.Contains(stderr, c.want) {
					t.Fatalf("%v: код %d, создано %q, stderr %q", extra, code, f.created, stderr)
				}
			}
		})
	}

	t.Run("GitLab", func(t *testing.T) {
		gl := map[string]string{"GITLAB_CI": "true", "CI_PROJECT_PATH": "o/r", "CI_COMMIT_SHA": "abc"}
		for _, c := range []struct {
			env   map[string]string
			extra []string
		}{
			{gl, nil},
			{gl, []string{"--dry-run"}},
			{ghMain, []string{"--forge", "gitlab"}},
			{ghMain, []string{"--forge", "gitlab", "--dry-run"}},
		} {
			d := releaseDir(t)
			g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
			stubGit(t, g)
			f := &fakeForge{}
			stubForge(t, f)
			dir := assetsDir(t, files, good)
			code, stdout, stderr := run(t, c.env, publishArgs(d, append([]string{"--assets-dir", dir}, c.extra...)...)...)
			if code != 2 || len(f.created) != 0 || len(g.calls) != 0 || !strings.Contains(stdout+stderr, "вложения на GitLab не поддерживаются") {
				t.Fatalf("%v: код %d, создано %q, git %q, stderr %q", c.extra, code, f.created, g.calls, stderr)
			}
		}
	})

	t.Run("dry-run", func(t *testing.T) {
		d := releaseDir(t)
		stubGit(t, &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}})
		f := &fakeForge{}
		stubForge(t, f)
		dir := assetsDir(t, files, good)
		code, stdout, stderr := run(t, ghMain, publishArgs(d, "--assets-dir", dir, "--dry-run")...)
		if code != 0 || len(f.created) != 0 {
			t.Fatalf("код %d, создано %q, stderr %q", code, f.created, stderr)
		}
		for _, name := range []string{"checksums.txt", "tool_darwin_arm64", "tool_linux_amd64"} {
			if !strings.Contains(stdout, name) {
				t.Fatalf("в dry-run нет %s: %q", name, stdout)
			}
		}
	})

	t.Run("выпуск", func(t *testing.T) {
		d := releaseDir(t)
		g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
		stubGit(t, g)
		f := &fakeForge{onCreate: func() { g.tags["v0.2.0"] = "abc" }}
		stubForge(t, f)
		dir := assetsDir(t, files, good)
		code, _, stderr := run(t, ghMain, publishArgs(d, "--assets-dir", dir)...)
		if code != 0 || len(f.assets) != 1 {
			t.Fatalf("код %d, stderr %q", code, stderr)
		}
		want := []forge.Asset{
			{Name: "checksums.txt", Path: filepath.Join(dir, "checksums.txt"), SHA256: sha256hex(good)},
			{Name: "tool_darwin_arm64", Path: filepath.Join(dir, "tool_darwin_arm64"), SHA256: sha256hex("darwin")},
			{Name: "tool_linux_amd64", Path: filepath.Join(dir, "tool_linux_amd64"), SHA256: sha256hex("linux")},
		}
		if !slices.Equal(f.assets[0], want) {
			t.Fatalf("вложения %v", f.assets[0])
		}
		s, _ := os.ReadFile(filepath.Join(d, "out", "summary", "release.md"))
		for _, part := range []string{
			"tool_linux_amd64", sha256hex("linux"), "tool_darwin_arm64", sha256hex("darwin"),
			"checksums.txt", sha256hex(good),
		} {
			if !strings.Contains(string(s), part) {
				t.Fatalf("в сводке нет %s: %q", part, s)
			}
		}
	})

	t.Run("без каталога", func(t *testing.T) {
		d := releaseDir(t)
		g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
		stubGit(t, g)
		f := &fakeForge{onCreate: func() { g.tags["v0.2.0"] = "abc" }}
		stubForge(t, f)
		if code, _, stderr := run(t, ghMain, publishArgs(d)...); code != 0 || len(f.assets) != 1 || f.assets[0] != nil {
			t.Fatalf("код %d, вложения %v, stderr %q", code, f.assets, stderr)
		}
	})
}

// noTagWaits убирает паузы между чтениями тега после публикации.
func noTagWaits(t *testing.T) {
	t.Helper()
	old := tagWaits
	tagWaits = make([]time.Duration, len(old))
	t.Cleanup(func() { tagWaits = old })
}

// hiddenTag — git ls-remote, который после создания релиза первые hide чтений не видит тег tag.
type hiddenTag struct {
	g       *fakeGit
	tag     string
	hide    int
	created bool
	reads   int
}

func (h *hiddenTag) run(ctx context.Context, env []string, args ...string) ([]byte, error) {
	out, err := h.g.run(ctx, env, args...)
	if !h.created || args[0] != "ls-remote" {
		return out, err
	}
	h.reads++
	if h.reads > h.hide {
		return out, err
	}
	var b strings.Builder
	for line := range strings.Lines(string(out)) {
		if !strings.HasSuffix(strings.TrimSpace(line), "refs/tags/"+h.tag) {
			b.WriteString(line)
		}
	}
	return []byte(b.String()), err
}

func stubHiddenTag(t *testing.T, hide int) (*hiddenTag, *fakeForge) {
	t.Helper()
	noTagWaits(t)
	h := &hiddenTag{g: &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}, tag: "v0.2.0", hide: hide}
	old := gitRun
	gitRun = h.run
	t.Cleanup(func() { gitRun = old })
	f := &fakeForge{onCreate: func() { h.g.tags["v0.2.0"] = "abc"; h.created = true }}
	stubForge(t, f)
	return h, f
}

// TestReleasePublishWaitsForTag — ls-remote видит тег не сразу после публикации: чтение повторяется.
func TestReleasePublishWaitsForTag(t *testing.T) {
	d := releaseDir(t)
	h, f := stubHiddenTag(t, 2)
	code, stdout, stderr := run(t, ghMain, publishArgs(d)...)
	if code != 0 || len(f.created) != 1 || h.reads != 3 || !strings.Contains(stdout, "выпущен v0.2.0") {
		t.Fatalf("код %d, чтений %d, stdout %q, stderr %q", code, h.reads, stdout, stderr)
	}
}

// TestReleasePublishTagNeverVisible — тег так и не виден: ошибка говорит, что релиз опубликован, и что делать.
func TestReleasePublishTagNeverVisible(t *testing.T) {
	d := releaseDir(t)
	h, _ := stubHiddenTag(t, 100)
	code, _, stderr := run(t, ghMain, publishArgs(d)...)
	want := len(tagWaits) + 1
	if code != 1 || h.reads != want {
		t.Fatalf("код %d, чтений %d (ожидалось %d), stderr %q", code, h.reads, want, stderr)
	}
	for _, s := range []string{"не виден на сервере после 5 попыток", "Релиз опубликован, выпуск не повторяйте", "git ls-remote", "gh workflow run <dispatch-workflow> --ref v0.2.0"} {
		if !strings.Contains(stderr, s) {
			t.Errorf("в ошибке нет %q: %q", s, stderr)
		}
	}
}

// TestReleasePublishTagReadFails — ls-remote падает после публикации: повторы, затем ошибка с подсказкой.
func TestReleasePublishTagReadFails(t *testing.T) {
	d := releaseDir(t)
	noTagWaits(t)
	g := &fakeGit{mainSHA: "abc", tags: map[string]string{"v0.1.0": "x"}}
	stubGit(t, g)
	reads := 0
	stubForge(t, &fakeForge{onCreate: func() { g.err = errors.New("сеть") }})
	old := gitRun
	gitRun = func(ctx context.Context, env []string, args ...string) ([]byte, error) {
		if g.err != nil {
			reads++
		}
		return g.run(ctx, env, args...)
	}
	t.Cleanup(func() { gitRun = old })
	code, _, stderr := run(t, ghMain, publishArgs(d)...)
	if code != 1 || reads != len(tagWaits)+1 || !strings.Contains(stderr, "тег не удалось прочитать: git ls-remote: сеть") || !strings.Contains(stderr, "Релиз опубликован") {
		t.Fatalf("код %d, чтений %d, stderr %q", code, reads, stderr)
	}
}
