// Команда fixture-service печатает версию и коммит сборки и выходит.
package main

import (
	"fmt"

	"github.com/a1exv1/go-platform-ci/tests/go-service/internal/app"
	"github.com/a1exv1/go-platform-ci/tests/go-service/internal/buildinfo"
	"github.com/a1exv1/go-platform-ci/tests/go-service/internal/domain"
)

func main() {
	fmt.Println(app.Describe(domain.Build{Version: buildinfo.Version(), Commit: buildinfo.Commit()}))
}
