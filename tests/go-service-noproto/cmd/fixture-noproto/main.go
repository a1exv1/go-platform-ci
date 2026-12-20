// Команда fixture-noproto печатает версию, коммит сборки и отчёт и выходит.
package main

import (
	"fmt"

	"github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/app"
	"github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/buildinfo"
	"github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/domain"
	"github.com/a1exv1/go-platform-ci/tests/go-service-noproto/internal/report"
)

func main() {
	b := domain.Build{Version: buildinfo.Version(), Commit: buildinfo.Commit()}
	fmt.Println(app.Describe(b))
	fmt.Println(report.Line(b))
}
