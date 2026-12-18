// Command platform-ci — логика общего CI платформы: сборка конфига golangci-lint,
// сверка версий, правила выпуска, нормализация окружения CI.
package main

import (
	"context"
	"os"

	"github.com/a1exv1/go-platform-ci/internal/cli"
)

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
