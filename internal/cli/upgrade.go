package cli

import (
	"context"
	"fmt"

	"github.com/a1exv1/go-platform-ci/internal/upgrade"
)

func runPlatformUpgrade(_ context.Context, args []string, env Env) int {
	fs := newFlags("platform-upgrade", env.Stderr)
	file := fs.String("file", ".platform.yaml", "файл с верхнеуровневой строкой template: vX.Y.Z")
	latest := fs.String("latest", "", "последняя версия шаблона vX.Y.Z; пусто — только проверить файл")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	b, ok := readFile("platform-upgrade", *file, env.Stderr)
	if !ok {
		return 2
	}
	r, err := upgrade.Compare(b, *latest)
	if err != nil {
		fmt.Fprintf(env.Stderr, "platform-upgrade: %s: %v\n", *file, err)
		return 2
	}
	fmt.Fprintln(env.Stdout, r.String())
	return 0
}
