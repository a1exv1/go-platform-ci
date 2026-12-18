package testreport

import (
	"fmt"
	"strings"
)

// Summary — сводка Markdown задачи тестов: заголовок с итогом по коду выхода, счётчики JUnit
// (если отчёт есть) и покрытие (если есть профиль).
func Summary(title string, exitCode int, junit *Counts, coverage *float64) string {
	outcome := "success"
	if exitCode != 0 {
		outcome = fmt.Sprintf("failure (код %d)", exitCode)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### %s: %s\n\n", title, outcome)
	if junit != nil {
		fmt.Fprintf(&b, "Тесты: %d, упало: %d, ошибок: %d, пропущено: %d\n\n", junit.Tests, junit.Failures, junit.Errors, junit.Skipped)
	} else {
		b.WriteString("Отчёта JUnit нет: тесты не запускались (например, не собрался пакет).\n\n")
	}
	if coverage != nil {
		fmt.Fprintf(&b, "Покрытие: %.1f%%\n", *coverage)
	}
	return b.String()
}

// TotalLine — строка итога покрытия для лога (regex покрытия GitLab), как у go tool cover -func.
func TotalLine(percent float64) string {
	return fmt.Sprintf("total:\t(statements)\t%.1f%%", percent)
}
