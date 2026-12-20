package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/lintreport"
)

// runLintReport пишет сводку Markdown по отчёту Code Climate golangci-lint и, с --annotations N, первые
// N замечаний аннотациями CI (на GitHub — workflow commands в stdout; на прочих CI аннотаций нет:
// GitLab показывает отчёт Code Quality сам). Аннотаций у шага GitHub ограниченное число, поэтому
// остальные — строкой «ещё M», а полный список — в сводке. Код 0 — сводка записана; 2 — неверные
// аргументы, нет отчёта при успешном линтере или отчёт не разобрался.
func runLintReport(_ context.Context, args []string, env Env) int {
	const cmd = "lint-report"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	report := fs.String("codeclimate", ".ci-out/lint.codeclimate.json", "отчёт Code Climate golangci-lint")
	summary := fs.String("summary", "", "куда записать сводку Markdown; пусто — не писать")
	title := fs.String("title", "lint", "заголовок сводки")
	annotations := fs.Int("annotations", 0, "сколько первых замечаний вывести аннотациями CI; 0 — ни одного")
	exitCode := fs.Int("exit-code", 0, "код выхода golangci-lint (не 0 и нет отчёта — линтер упал до отчёта)")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *annotations < 0 {
		fail(env, cmd, "--annotations не может быть отрицательным: %d", *annotations)
		return 2
	}
	if err := ciout.Remove(*summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	b, err := os.ReadFile(*report)
	if errors.Is(err, os.ErrNotExist) && *exitCode != 0 {
		// golangci-lint упал до отчёта (ошибка конфигурации, загрузки пакетов): причина — в его выводе.
		if *summary != "" {
			msg := fmt.Sprintf("## %s\n\nОтчёта нет: golangci-lint завершился с кодом %d до отчёта, причина — в логе задачи.\n", *title, *exitCode)
			if err := ciout.WriteFile(*summary, []byte(msg)); err != nil {
				fail(env, cmd, "%v", err)
				return 2
			}
		}
		return 0
	}
	if err != nil {
		fail(env, cmd, "%s: %v", *report, err)
		return 2
	}
	issues, err := lintreport.Parse(b)
	if err != nil {
		fail(env, cmd, "%s: %v", *report, err)
		return 2
	}
	if *summary != "" {
		if err := ciout.WriteFile(*summary, []byte(lintreport.Summary(*title, issues, *report))); err != nil {
			fail(env, cmd, "%v", err)
			return 2
		}
	}
	if *annotations == 0 || ci.Host != "github" {
		return 0
	}
	for i, is := range issues {
		if i == *annotations {
			fmt.Fprintf(env.Stdout, "%s: ещё %d замечаний без аннотаций — полный список в сводке задачи и в логе выше\n", cmd, len(issues)-i)
			break
		}
		fmt.Fprintln(env.Stdout, ci.AnnotationLine("error", is.Path, is.Line, 0, is.Linter, is.Text))
	}
	return 0
}
