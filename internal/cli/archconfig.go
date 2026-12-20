package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/archconfig"
)

// archGenerated — начало заголовка собранного .go-arch-lint.yml: только такой файл arch-config перезаписывает.
const archGenerated = "# Сгенерировано platform-ci arch-config"

// runArchConfig собирает .go-arch-lint.yml из файла платформы и файла автора. Нет файла платформы —
// ничего не делает: сервис без генератора держит свой .go-arch-lint.yml.
func runArchConfig(_ context.Context, args []string, env Env) int {
	const cmd = "arch-config"
	fset := newFlags(cmd, env.Stderr)
	platformFile := fset.String("platform", archconfig.DefaultPlatformFile, "файл платформы (пишет генератор шаблона); нет — используется --out как есть")
	local := fset.String("local", archconfig.DefaultLocalFile, "файл автора сервиса; файла может не быть")
	out := fset.String("out", archconfig.DefaultOutFile, "куда записать результат (конфиг go-arch-lint)")
	if !parse(fset, args, env.Stderr) {
		return 2
	}
	p, ok := readOptional(cmd, *platformFile, env.Stderr)
	if !ok {
		return 2
	}
	l, ok := readOptional(cmd, *local, env.Stderr)
	if !ok {
		return 2
	}
	cur, ok := readOptional(cmd, *out, env.Stderr)
	if !ok {
		return 2
	}
	generated := cur != nil && strings.HasPrefix(string(cur), archGenerated)
	if p == nil {
		if generated {
			fmt.Fprintf(env.Stderr, "%s: %s собран arch-config, но %s нет: правила платформы устарели — верните %s или удалите %s\n",
				cmd, *out, *platformFile, *platformFile, *out)
			return 2
		}
		if l != nil {
			fmt.Fprintf(env.Stderr, "%s: есть %s, но нет %s: файл автора дополняет файл платформы\n", cmd, *local, *platformFile)
			return 2
		}
		fmt.Fprintf(env.Stderr, "%s: нет %s — используется %s как есть\n", cmd, *platformFile, *out)
		return 0
	}
	if cur != nil && !generated {
		fmt.Fprintf(env.Stderr, "%s: %s не собран arch-config, а правила задаёт %s: перенесите свои правила в %s и удалите %s\n",
			cmd, *out, *platformFile, *local, *out)
		return 2
	}
	res, err := archconfig.Build(archconfig.Options{
		Platform: p, Local: l, PlatformFile: *platformFile, LocalFile: *local, Version: Version(),
	})
	if err != nil {
		fmt.Fprintf(env.Stderr, "%s: %v\n", cmd, err)
		if errors.Is(err, archconfig.ErrInput) {
			return 2
		}
		return 1
	}
	if err := writeAtomic(*out, res); err != nil {
		fmt.Fprintf(env.Stderr, "%s: запись %v\n", cmd, err)
		return 2
	}
	return 0
}
