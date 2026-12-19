package cli

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

type loginCall struct {
	args  []string
	stdin string
}

// stubLogin подменяет запуск ko login: запоминает argv и stdin, пишет в потоки заданный вывод.
func stubLogin(t *testing.T, out string, err error) *[]loginCall {
	t.Helper()
	var calls []loginCall
	old := runToolStdin
	runToolStdin = func(_ context.Context, stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
		b, _ := io.ReadAll(stdin)
		calls = append(calls, loginCall{append([]string{name}, args...), string(b)})
		_, _ = io.WriteString(stdout, out)
		_, _ = io.WriteString(stderr, out)
		return err
	}
	t.Cleanup(func() { runToolStdin = old })
	return &calls
}

var glLogin = map[string]string{
	"GITLAB_CI":            "true",
	"CI_REGISTRY":          "registry.example.com",
	"CI_REGISTRY_USER":     "gitlab-ci-token",
	"CI_REGISTRY_PASSWORD": "s3cr3t-pass",
}

func TestRegistryLogin(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	calls := stubLogin(t, "logged in\n", nil)
	code, stdout, stderr := run(t, glLogin, "registry-login")
	if code != 0 {
		t.Fatalf("код %d: %s %s", code, stdout, stderr)
	}
	c := (*calls)[0]
	want := []string{toolPath(t, "ko", "v0.19.2"), "login", "registry.example.com", "-u", "gitlab-ci-token", "--password-stdin"}
	if !slices.Equal(c.args, want) {
		t.Fatalf("args %q, want %q", c.args, want)
	}
	if c.stdin != "s3cr3t-pass\n" {
		t.Fatalf("stdin %q", c.stdin)
	}
	for _, a := range c.args {
		if strings.Contains(a, "s3cr3t-pass") {
			t.Fatalf("пароль в argv: %q", c.args)
		}
	}
	if strings.Contains(stdout+stderr, "s3cr3t-pass") {
		t.Fatalf("пароль в выводе: %q %q", stdout, stderr)
	}
}

func TestRegistryLoginCustomEnv(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	calls := stubLogin(t, "", nil)
	env := map[string]string{"MY_USER": "u", "MY_PASS": "p"}
	code, _, stderr := run(t, env, "registry-login", "--server", "r.io", "--user-env", "MY_USER", "--password-env", "MY_PASS")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	c := (*calls)[0]
	want := []string{toolPath(t, "ko", "v0.19.2"), "login", "r.io", "-u", "u", "--password-stdin"}
	if !slices.Equal(c.args, want) || c.stdin != "p\n" {
		t.Fatalf("%+v, want args %q", c, want)
	}
}

func TestRegistryLoginScrubsKoOutput(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	stubLogin(t, "error: bad credentials s3cr3t-pass echoed\n", errors.New("exit status 1"))
	code, stdout, stderr := run(t, glLogin, "registry-login")
	if code != 1 {
		t.Fatalf("код %d", code)
	}
	if strings.Contains(stdout+stderr, "s3cr3t-pass") {
		t.Fatalf("пароль в выводе: %q %q", stdout, stderr)
	}
	if !strings.Contains(stderr, "вход в реестр") {
		t.Fatalf("stderr %q", stderr)
	}
}

func TestRegistryLoginArgs(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	calls := stubLogin(t, "", nil)
	empty := with(glLogin, "CI_REGISTRY_PASSWORD", "")
	if code, _, stderr := run(t, empty, "registry-login"); code != 2 || !strings.Contains(stderr, "CI_REGISTRY_PASSWORD") {
		t.Fatalf("пустой пароль: код %d, %q", code, stderr)
	}
	if code, _, stderr := run(t, map[string]string{"CI_REGISTRY_USER": "u", "CI_REGISTRY_PASSWORD": "p"}, "registry-login"); code != 2 || !strings.Contains(stderr, "задайте --server или запустите в GitLab CI") {
		t.Fatalf("без сервера: код %d, %q", code, stderr)
	}
	// --ko-version убран в v0.5: версия ko — в манифесте toolset.
	if code, _, stderr := run(t, glLogin, "registry-login", "--ko-version", "v0.19.2"); code != 2 || !strings.Contains(stderr, "ko-version") {
		t.Fatalf("--ko-version: код %d %q", code, stderr)
	}
	if len(*calls) != 0 {
		t.Fatalf("ko запущен при ошибке аргументов: %v", *calls)
	}
}
