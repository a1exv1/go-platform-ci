package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/forge"
)

// newFlags — набор флагов подкоманды; ошибки разбора печатаются в stderr.
func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// parse разбирает флаги; лишние позиционные аргументы — ошибка. false — код выхода 2.
func parse(fs *flag.FlagSet, args []string, stderr io.Writer) bool {
	if err := fs.Parse(args); err != nil {
		return false
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "%s: лишние аргументы: %s\n", fs.Name(), strings.Join(fs.Args(), " "))
		return false
	}
	return true
}

// readFile читает файл; ошибка печатается как «<подкоманда>: <путь> не найден».
func readFile(cmd, path string, stderr io.Writer) ([]byte, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // путь — аргумент CLI, читать файлы пользователя и есть задача
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s не найден или не читается: %v\n", cmd, path, err)
		return nil, false
	}
	return b, true
}

// listFlag — повторяемый строковый флаг; значение может быть списком через запятую.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(v string) error {
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			*l = append(*l, s)
		}
	}
	return nil
}

// flagSet сообщает, задан ли флаг явно.
func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// fail печатает ошибку подкоманды cmd в stderr («cmd: сообщение») и, если CI это умеет,
// аннотацию в stdout (cienv.Env.ErrorLine).
func fail(env Env, cmd, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintf(env.Stderr, "%s: %s\n", cmd, msg)
	if l := cienv.Detect(env.Getenv).ErrorLine(cmd, msg); l != "" {
		fmt.Fprintln(env.Stdout, l)
	}
}

// forgeFlags — флаги выбора хостинга для подкоманд с операциями хостинга.
type forgeFlags struct{ kind, apiURL, repo *string }

func (f *forgeFlags) register(fs *flag.FlagSet) {
	f.kind = fs.String("forge", "", "хостинг github или gitlab; пусто — по окружению CI")
	f.apiURL = fs.String("api-url", "", "адрес API хостинга; пусто — из окружения CI (GITHUB_API_URL, CI_API_V4_URL) или адреса сервера")
	f.repo = fs.String("repo", "", "репозиторий owner/repo (путь проекта на GitLab); пусто — из окружения CI")
}

func (f *forgeFlags) options() forge.Options {
	return forge.Options{Kind: *f.kind, APIURL: *f.apiURL, Repo: *f.repo}
}
