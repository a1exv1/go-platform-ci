package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ghEventEnv — окружение GitHub Actions с событием body (пусто — без GITHUB_EVENT_PATH).
func ghEventEnv(t *testing.T, body string) map[string]string {
	t.Helper()
	env := map[string]string{
		"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "o/r", "GITHUB_SERVER_URL": "https://github.com",
		"GH_TOKEN": "tok", "GITHUB_SHA": "abc",
	}
	if body != "" {
		p := filepath.Join(t.TempDir(), "event.json")
		write(t, filepath.Dir(p), "event.json", body)
		env["GITHUB_EVENT_PATH"] = p
	}
	return env
}

func TestReleaseCheckPrivateRepoSkipsProxy(t *testing.T) {
	cases := []struct {
		name   string
		env    func(t *testing.T) map[string]string
		forge  *fakeForge
		api    bool // ожидался запрос видимости к API
		output string
	}{
		{"событие GitHub", func(t *testing.T) map[string]string {
			return ghEventEnv(t, `{"repository":{"private":true,"visibility":"private"}}`)
		}, &fakeForge{}, false, "репозиторий private (окружение CI)"},
		{
			"без события — API", func(t *testing.T) map[string]string { return ghEventEnv(t, "") },
			&fakeForge{visibility: "private"}, true, "репозиторий private (API хостинга)",
		},
		{"internal", func(t *testing.T) map[string]string {
			return ghEventEnv(t, `{"repository":{"visibility":"internal"}}`)
		}, &fakeForge{}, false, "репозиторий internal"},
		{"GitLab", func(*testing.T) map[string]string {
			return map[string]string{"GITLAB_CI": "true", "CI_PROJECT_VISIBILITY": "private", "CI_PROJECT_PATH": "g/p"}
		}, &fakeForge{}, false, "репозиторий private (окружение CI)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := releaseDir(t)
			calls := stubDownload(t, nil)
			stubForge(t, c.forge)
			code, stdout, stderr := run(t, c.env(t), releaseArgs(d)...)
			if code != 0 || !strings.Contains(stdout, c.output) || !strings.Contains(stdout, "проверка прокси пропущена") {
				t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			// Путь приватного модуля на proxy.golang.org и sum.golang.org не уходит.
			if len(*calls) != 0 {
				t.Fatalf("запрос к прокси: %q", *calls)
			}
			if (c.forge.visCalls > 0) != c.api {
				t.Fatalf("запросов видимости к API: %d", c.forge.visCalls)
			}
		})
	}
}

func TestReleaseCheckPublicRepoChecksProxy(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	stubForge(t, &fakeForge{})
	code, stdout, stderr := run(t, ghEventEnv(t, `{"repository":{"private":false,"visibility":"public"}}`), releaseArgs(d)...)
	if code != 0 || len(*calls) != 1 || strings.Contains(stdout, "пропущена") {
		t.Fatalf("код %d, вызовы %q, stdout %q, stderr %q", code, *calls, stdout, stderr)
	}
}

func TestReleaseCheckVisibilityUnknownFails(t *testing.T) {
	d := releaseDir(t)
	calls := stubDownload(t, nil)
	stubForge(t, &fakeForge{visErr: errors.New("HTTP 403")})
	code, _, stderr := run(t, ghEventEnv(t, ""), releaseArgs(d)...)
	if code != 1 || !strings.Contains(stderr, "видимость репозитория не определена") || len(*calls) != 0 {
		t.Fatalf("код %d, вызовы %q, stderr %q", code, *calls, stderr)
	}
}

func TestRepoVisibility(t *testing.T) {
	cases := []struct {
		name   string
		env    func(t *testing.T) map[string]string
		forge  *fakeForge
		want   string
		stderr string
	}{
		{"событие public", func(t *testing.T) map[string]string {
			return ghEventEnv(t, `{"repository":{"private":false,"visibility":"public"}}`)
		}, &fakeForge{}, "public", ""},
		{
			"schedule — API", func(t *testing.T) map[string]string { return ghEventEnv(t, `{"schedule":"0 0 * * *"}`) },
			&fakeForge{visibility: "private"}, "private", "",
		},
		{
			"ошибка API — unknown", func(t *testing.T) map[string]string { return ghEventEnv(t, "") },
			&fakeForge{visErr: errors.New("HTTP 403")}, "unknown", "видимость репозитория не определена",
		},
		{"вне CI — unknown", func(*testing.T) map[string]string { return nil }, &fakeForge{}, "unknown", "вне CI"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubForge(t, c.forge)
			out := filepath.Join(t.TempDir(), ".ci-out", "repo-visibility.env")
			code, _, stderr := run(t, c.env(t), "repo-visibility", "--env", out)
			if code != 0 {
				t.Fatalf("код %d: %s", code, stderr)
			}
			b, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(b); got != "PLATFORM_CI_REPO_VISIBILITY="+c.want+"\n" {
				t.Fatalf("файл %q", got)
			}
			if c.stderr != "" && !strings.Contains(stderr, c.stderr) {
				t.Fatalf("stderr %q", stderr)
			}
		})
	}
}
