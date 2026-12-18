package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/gomod"
	"github.com/a1exv1/go-platform-ci/internal/testreport"
)

// gitPrefix — путь рабочего каталога от корня репозитория («tests/m/» или ""), подменяется в тестах.
var gitPrefix = readGitPrefix

func readGitPrefix(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-prefix").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// runTestReport пишет сводку и Cobertura по итогам задачи test. Вызывается из defer: задачи,
// поэтому работает и при упавших тестах; код выхода задачи даёт gotestsum, а не эта команда.
// Код 0 — отчёты записаны (даже если JUnit или профиля нет); 2 — неверные аргументы или
// отчёт не записался.
func runTestReport(ctx context.Context, args []string, env Env) int {
	const cmd = "test-report"
	fs := newFlags(cmd, env.Stderr)
	junit := fs.String("junit", "", "JUnit XML gotestsum (нет файла — тесты не запускались)")
	coverage := fs.String("coverage", "", "профиль покрытия Go; пусто — без покрытия")
	cobertura := fs.String("cobertura", "", "куда записать Cobertura XML; пусто — не писать")
	summary := fs.String("summary", "", "куда записать сводку Markdown (обязательно)")
	title := fs.String("title", "test", "заголовок сводки")
	exitCode := fs.Int("exit-code", 0, "код выхода тестов")
	goMod := fs.String("go-mod", "go.mod", "go.mod модуля (путь модуля для путей Cobertura)")
	prefix := fs.String("prefix", "", "путь модуля от корня репозитория; по умолчанию git rev-parse --show-prefix")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *summary == "" {
		fail(env, cmd, "укажите --summary")
		return 2
	}
	if !flagSet(fs, "prefix") {
		*prefix = gitPrefix(ctx)
	}

	var counts *testreport.Counts
	if *junit != "" {
		b, err := os.ReadFile(*junit)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			fail(env, cmd, "%s: %v", *junit, err)
			return 2
		default:
			c, err := testreport.ParseJUnit(b)
			if err != nil {
				fail(env, cmd, "%s: %v", *junit, err)
				return 2
			}
			counts = &c
		}
	}

	var percent *float64
	if *coverage != "" {
		b, err := os.ReadFile(*coverage)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			fail(env, cmd, "%s: %v", *coverage, err)
			return 2
		default:
			p, err := testreport.ParseProfile(b)
			if err != nil {
				fail(env, cmd, "%s: %v", *coverage, err)
				return 2
			}
			v := p.Percent()
			percent = &v
			fmt.Fprintln(env.Stdout, testreport.TotalLine(v))
			if *cobertura != "" {
				gm, ok := readFile(cmd, *goMod, env.Stderr)
				if !ok {
					return 2
				}
				module, err := gomod.ModulePath(gm)
				if err != nil {
					fail(env, cmd, "%s: %v", *goMod, err)
					return 2
				}
				x, err := testreport.Cobertura(p, module, *prefix)
				if err == nil {
					err = ciout.WriteFile(*cobertura, x)
				}
				if err != nil {
					fail(env, cmd, "Cobertura не записан: %v", err)
					return 2
				}
			}
		}
	}
	if err := ciout.WriteFile(*summary, []byte(testreport.Summary(*title, *exitCode, counts, percent))); err != nil {
		fail(env, cmd, "сводка не записана: %v", err)
		return 2
	}
	return 0
}
