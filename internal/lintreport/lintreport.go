// Package lintreport — сводка Markdown и аннотации CI по отчёту golangci-lint в формате Code Climate.
// Так замечания видны там, где code scanning (SARIF) недоступен: в приватном репозитории без платной
// функции GitHub Code Security.
package lintreport

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MaxSummaryRows — строк таблицы в сводке; сводка шага GitHub ограничена 1 МиБ.
const MaxSummaryRows = 1000

// Issue — замечание линтера.
type Issue struct {
	// Path — путь от корня репозитория (golangci-lint --path-prefix).
	Path string
	// Line — строка с 1; 0 — неизвестна.
	Line int
	// Linter — имя линтера (check_name).
	Linter string
	// Text — текст замечания без префикса «<линтер>: ».
	Text string
}

// Parse разбирает отчёт Code Climate golangci-lint и сортирует замечания по файлу и строке.
func Parse(b []byte) ([]Issue, error) {
	var raw []struct {
		Description string `json:"description"`
		CheckName   string `json:"check_name"`
		Location    struct {
			Path  string `json:"path"`
			Lines struct {
				Begin int `json:"begin"`
			} `json:"lines"`
		} `json:"location"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("отчёт Code Climate: %w", err)
	}
	issues := make([]Issue, 0, len(raw))
	for _, r := range raw {
		issues = append(issues, Issue{
			Path:   r.Location.Path,
			Line:   r.Location.Lines.Begin,
			Linter: r.CheckName,
			Text:   strings.TrimPrefix(r.Description, r.CheckName+": "),
		})
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Path != issues[j].Path {
			return issues[i].Path < issues[j].Path
		}
		return issues[i].Line < issues[j].Line
	})
	return issues, nil
}

// Summary — сводка Markdown: число замечаний и таблица (не больше MaxSummaryRows строк; об остальных —
// строка со ссылкой на отчёт report).
func Summary(title string, issues []Issue, report string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", title)
	if len(issues) == 0 {
		b.WriteString("Замечаний нет.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Замечаний: %d.\n\n| Файл | Строка | Линтер | Замечание |\n|---|---|---|---|\n", len(issues))
	for i, is := range issues {
		if i == MaxSummaryRows {
			fmt.Fprintf(&b, "\nИ ещё %d — полный список в %s (артефакт задачи).\n", len(issues)-MaxSummaryRows, report)
			break
		}
		line := ""
		if is.Line > 0 {
			line = strconv.Itoa(is.Line)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", cell(is.Path), line, cell(is.Linter), cell(is.Text))
	}
	return b.String()
}

// cell — текст ячейки таблицы Markdown: | экранируется, переводы строк — пробелы.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}
