package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/a1exv1/go-platform-ci/toolset"
)

// Значения по умолчанию общих флагов tool.
const (
	defaultOverlay  = ".platform-tools.yaml"
	defaultToolsDir = ".bin/tools"
	toolsDirEnv     = "PLATFORM_CI_TOOLS_DIR"
)

// execTool заменяет процесс platform-ci инструментом (все платформы — Unix).
// Подменяется в тестах.
var execTool = syscall.Exec

// toolBaseURL — адрес выпусков для установщика. Подменяется в тестах.
var toolBaseURL = toolset.DefaultBaseURL

// toolGOOS, toolGOARCH — платформа инструментов: платформа самого platform-ci.
// Подменяются в тестах.
var toolGOOS, toolGOARCH = runtime.GOOS, runtime.GOARCH

// configError — ошибка аргументов, манифеста или дополнения: код выхода 2.
type configError struct{ error }

func (e configError) Unwrap() error { return e.error }

// toolExitCode — 2 для configError, иначе 1 (скачивание, проверка хеша).
func toolExitCode(err error) int {
	var ce configError
	if errors.As(err, &ce) {
		return 2
	}
	return 1
}

// toolSet — манифест с дополнением и установщик в каталоге инструментов.
type toolSet struct {
	tools []toolset.Tool
	in    *toolset.Installer
}

// loadToolSet читает манифест и дополнение overlay; dir пуст — $PLATFORM_CI_TOOLS_DIR
// или .bin/tools. Каталог становится абсолютным: путь бинарника годится из любого каталога.
func loadToolSet(env Env, overlay, dir string) (*toolSet, error) {
	tools, err := toolset.Load(overlay)
	if err != nil {
		return nil, configError{err}
	}
	if dir == "" {
		dir = env.Getenv(toolsDirEnv)
	}
	if dir == "" {
		dir = defaultToolsDir
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, configError{fmt.Errorf("каталог инструментов %s: %w", dir, err)}
	}
	return &toolSet{tools: tools, in: &toolset.Installer{
		Dir: abs, BaseURL: toolBaseURL, GOOS: toolGOOS, GOARCH: toolGOARCH, Log: env.Stderr,
	}}, nil
}

func (s *toolSet) find(name string) (toolset.Tool, error) {
	t, ok := toolset.Find(s.tools, name)
	if !ok {
		names := make([]string, 0, len(s.tools))
		for _, x := range s.tools {
			names = append(names, x.Name)
		}
		return toolset.Tool{}, configError{fmt.Errorf("инструмента %q нет в манифесте (есть: %s)", name, strings.Join(names, ", "))}
	}
	// Имена вложений для платформы: ошибка здесь — ошибка манифеста (код 2),
	// а не скачивания.
	if _, err := t.Resolve(toolGOOS, toolGOARCH); err != nil {
		return toolset.Tool{}, configError{err}
	}
	return t, nil
}

// toolNames разбирает флаги действия и возвращает имена. Флаги задаются
// до имён: флаг после имени — ошибка, а не имя инструмента. false — код 2.
func toolNames(fs *flag.FlagSet, args []string, env Env) ([]string, bool) {
	if err := fs.Parse(args); err != nil {
		return nil, false
	}
	for _, a := range fs.Args() {
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(env.Stderr, "%s: флаги задаются до имён инструментов: %s\n", fs.Name(), a)
			return nil, false
		}
	}
	return fs.Args(), true
}

// toolCommand — команда запуска инструмента name для подкоманд platform-ci:
// []string{путь} или []string{"go", "run", "pkg@версия"}. Манифест — встроенный
// с дополнением .platform-tools.yaml, каталог — $PLATFORM_CI_TOOLS_DIR или .bin/tools.
// Код выхода для ошибки — toolExitCode.
func toolCommand(ctx context.Context, env Env, name string) ([]string, error) {
	s, err := loadToolSet(env, defaultOverlay, "")
	if err != nil {
		return nil, err
	}
	t, err := s.find(name)
	if err != nil {
		return nil, err
	}
	argv, err := s.in.Command(ctx, t, "")
	if err != nil {
		return nil, fmt.Errorf("инструмент %s: %w", name, err)
	}
	return argv, nil
}

type toolAction struct {
	name, args, summary string
	run                 func(ctx context.Context, fs *flag.FlagSet, args []string, load func() (*toolSet, error), env Env) int
}

func toolActions() []toolAction {
	return []toolAction{
		{"run", "[--version V] <имя> [-- аргументы…]", "поставить и запустить вместо себя", runToolRun},
		{"install", "[--version V] [<имя>…]", "поставить перечисленные или все", runToolInstall},
		{"path", "<имя>", "поставить и напечатать путь к бинарнику", runToolPath},
		{"list", "", "таблица инструментов манифеста", runToolList},
	}
}

func toolUsage(env Env) {
	var b strings.Builder
	b.WriteString("использование: platform-ci tool <действие> [--overlay файл] [--dir каталог] …\n\nдействия:\n")
	for _, a := range toolActions() {
		fmt.Fprintf(&b, "  %-8s %-38s %s\n", a.name, a.args, a.summary)
	}
	fmt.Fprint(env.Stderr, b.String())
}

// runToolCmd выбирает действие tool. Действие получает набор флагов с общими
// флагами --overlay и --dir и load, который читает манифест после разбора флагов.
func runToolCmd(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 {
		toolUsage(env)
		return 2
	}
	for _, a := range toolActions() {
		if a.name != args[0] {
			continue
		}
		fs := newFlags("tool "+a.name, env.Stderr)
		overlay := fs.String("overlay", defaultOverlay, "дополнение манифеста")
		dir := fs.String("dir", "", "каталог инструментов; пусто — $"+toolsDirEnv+" или "+defaultToolsDir)
		load := func() (*toolSet, error) { return loadToolSet(env, *overlay, *dir) }
		return a.run(ctx, fs, args[1:], load, env)
	}
	fmt.Fprintf(env.Stderr, "tool: неизвестное действие %q\n", args[0])
	toolUsage(env)
	return 2
}

// toolFail печатает ошибку и возвращает её код выхода.
func toolFail(env Env, err error) int {
	fmt.Fprintf(env.Stderr, "platform-ci tool: %v\n", err)
	return toolExitCode(err)
}

func runToolRun(ctx context.Context, fs *flag.FlagSet, args []string, load func() (*toolSet, error), env Env) int {
	version := fs.String("version", "", "версия вместо манифеста: всегда go run (для отладки)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		fmt.Fprintf(env.Stderr, "tool run: флаги задаются до имени инструмента: %s\n", rest[0])
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(env.Stderr, "tool run: укажите имя инструмента")
		return 2
	}
	name, toolArgs := rest[0], rest[1:]
	if len(toolArgs) > 0 {
		if toolArgs[0] != "--" {
			fmt.Fprintf(env.Stderr, "tool run: аргументы инструмента передаются после --: tool run %s -- %s\n", name, strings.Join(toolArgs, " "))
			return 2
		}
		toolArgs = toolArgs[1:]
	}
	s, err := load()
	if err != nil {
		return toolFail(env, err)
	}
	t, err := s.find(name)
	if err != nil {
		return toolFail(env, err)
	}
	argv, err := s.in.Command(ctx, t, *version)
	if err != nil {
		return toolFail(env, err)
	}
	argv0 := argv[0]
	if !strings.ContainsRune(argv0, '/') {
		if argv0, err = exec.LookPath(argv0); err != nil {
			return toolFail(env, fmt.Errorf("%s не найден в PATH: %w", argv[0], err))
		}
	}
	argv = append(argv, toolArgs...)
	if err := execTool(argv0, argv, os.Environ()); err != nil {
		return toolFail(env, fmt.Errorf("запуск %s: %w", argv0, err))
	}
	return 0
}

func runToolInstall(ctx context.Context, fs *flag.FlagSet, args []string, load func() (*toolSet, error), env Env) int {
	version := fs.String("version", "", "версия вместо манифеста: ставить нечего, запуск через go run")
	names, ok := toolNames(fs, args, env)
	if !ok {
		return 2
	}
	if *version != "" && len(names) == 0 {
		fmt.Fprintln(env.Stderr, "tool install: --version задаётся вместе с именами инструментов")
		return 2
	}
	s, err := load()
	if err != nil {
		return toolFail(env, err)
	}
	if len(names) == 0 {
		for _, t := range s.tools {
			names = append(names, t.Name)
		}
	}
	// Все имена проверяются до установки; повтор имени ставит инструмент один раз.
	var selected []toolset.Tool
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		t, err := s.find(n)
		if err != nil {
			return toolFail(env, err)
		}
		selected = append(selected, t)
	}
	code := 0
	for _, t := range selected {
		if *version != "" {
			fmt.Fprintf(env.Stderr, "platform-ci tool: %s %s: ставить нечего, запуск через go run %s@%s (версия перекрыта флагом --version)\n",
				t.Name, *version, t.GoPackage, *version)
			continue
		}
		_, err := s.in.Install(ctx, t)
		switch {
		case errors.Is(err, toolset.ErrFromSource):
			r, _ := t.Resolve(toolGOOS, toolGOARCH)
			fmt.Fprintf(env.Stderr, "platform-ci tool: %s %s: ставить нечего, запуск через go run %s@%s (%s)\n",
				t.Name, t.Version, t.GoPackage, t.Version, r.Reason)
		case err != nil:
			code = max(code, toolFail(env, err))
		}
	}
	return code
}

func runToolPath(ctx context.Context, fs *flag.FlagSet, args []string, load func() (*toolSet, error), env Env) int {
	names, ok := toolNames(fs, args, env)
	if !ok {
		return 2
	}
	if len(names) != 1 {
		fmt.Fprintln(env.Stderr, "tool path: укажите одно имя инструмента")
		return 2
	}
	s, err := load()
	if err != nil {
		return toolFail(env, err)
	}
	t, err := s.find(names[0])
	if err != nil {
		return toolFail(env, err)
	}
	p, err := s.in.Install(ctx, t)
	if errors.Is(err, toolset.ErrFromSource) {
		fmt.Fprintf(env.Stderr, "platform-ci tool: %v\nподсказка: запускайте через platform-ci tool run %s\n", err, t.Name)
		return 1
	}
	if err != nil {
		return toolFail(env, err)
	}
	fmt.Fprintln(env.Stdout, p)
	return 0
}

func runToolList(_ context.Context, fs *flag.FlagSet, args []string, load func() (*toolSet, error), env Env) int {
	names, ok := toolNames(fs, args, env)
	if !ok {
		return 2
	}
	if len(names) != 0 {
		fmt.Fprintf(env.Stderr, "tool list: лишние аргументы: %s\n", strings.Join(names, " "))
		return 2
	}
	s, err := load()
	if err != nil {
		return toolFail(env, err)
	}
	w := tabwriter.NewWriter(env.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ИМЯ\tВЕРСИЯ\tИСТОЧНИК\tСПОСОБ\tУСТАНОВЛЕН")
	for _, t := range s.tools {
		source := "дополнение"
		if t.Source == toolset.SourceEmbedded {
			source = "встроенный"
		}
		method := "binary"
		if r, err := t.Resolve(toolGOOS, toolGOARCH); err != nil || r.FromSource {
			method = "go run"
		}
		installed := "нет"
		if s.in.Installed(t) {
			installed = "установлен"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", t.Name, t.Version, source, method, installed)
	}
	if err := w.Flush(); err != nil {
		return toolFail(env, err)
	}
	return 0
}
