// Package report — компонент автора сервиса (.go-arch-lint.local.yml); зависит только от domain.
package report

import "github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/domain"

// Line возвращает строку отчёта о сборке.
func Line(b domain.Build) string {
	return "report: " + b.Version
}
