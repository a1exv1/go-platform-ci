package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// runToolStdin запускает инструмент с данными на stdin. Подменяется в тестах.
var runToolStdin = func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // инструмент и аргументы задаёт platform-ci, не оболочка
	cmd.Env = os.Environ()
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// runRegistryLogin входит во встроенный реестр через ko login; пароль идёт только через stdin.
func runRegistryLogin(ctx context.Context, args []string, env Env) int {
	const cmd = "registry-login"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	koVersion := fs.String("ko-version", "", "версия ko для go run (обязательно)")
	server := fs.String("server", "", "адрес реестра; пусто — CI_REGISTRY в GitLab CI")
	userEnv := fs.String("user-env", "CI_REGISTRY_USER", "имя переменной окружения с пользователем")
	passEnv := fs.String("password-env", "CI_REGISTRY_PASSWORD", "имя переменной окружения с паролем")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *koVersion == "" {
		fail(env, cmd, "укажите --ko-version")
		return 2
	}
	srv := *server
	if srv == "" && ci.Host == "gitlab" {
		srv = env.Getenv("CI_REGISTRY")
	}
	if srv == "" {
		fail(env, cmd, "вход в реестр: задайте --server или запустите в GitLab CI")
		return 2
	}
	user, pass := env.Getenv(*userEnv), env.Getenv(*passEnv)
	if user == "" {
		fail(env, cmd, "переменная %s пуста: нет пользователя для входа в %s", *userEnv, srv)
		return 2
	}
	if pass == "" {
		fail(env, cmd, "переменная %s пуста: нет пароля для входа в %s", *passEnv, srv)
		return 2
	}
	var out, errb bytes.Buffer
	err := runToolStdin(ctx, strings.NewReader(pass+"\n"), &out, &errb, "go",
		"run", "github.com/google/ko@"+*koVersion, "login", srv, "-u", user, "--password-stdin")
	// ko может повторить введённое в своём выводе: пароль вычищается до печати.
	_, _ = io.WriteString(env.Stdout, scrub(out.String(), pass))
	_, _ = io.WriteString(env.Stderr, scrub(errb.String(), pass))
	if err != nil {
		fail(env, cmd, "вход в реестр %s не удался: %s", srv, scrub(err.Error(), pass))
		return 1
	}
	return 0
}

// scrub заменяет секрет в тексте.
func scrub(s, secret string) string {
	return strings.ReplaceAll(s, secret, "***")
}
