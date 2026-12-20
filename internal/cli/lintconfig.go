package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/gomod"
	"github.com/a1exv1/go-platform-ci/internal/lintconfig"
)

func runLintConfig(_ context.Context, args []string, env Env) int {
	fset := newFlags("lint-config", env.Stderr)
	platformFile := fset.String("platform", lintconfig.DefaultPlatformFile, "слой платформы (пишет генератор шаблона) между эталоном и --local; файла может не быть")
	local := fset.String("local", lintconfig.DefaultLocalFile, "слой автора сервиса, последний; файла может не быть")
	goMod := fset.String("go-mod", "go.mod", "go.mod модуля")
	platformPrefix := fset.String("platform-prefix", "github.com/a1exv1/go-platform-", "префикс путей модулей платформы: им нельзя отключать правила")
	goimports := fset.String("goimports-prefix", "", "goimports.local-prefixes; пусто — "+lintconfig.PlatformGoimportsPrefix+" для модуля платформы, иначе путь модуля")
	out := fset.String("out", ".golangci.yml", "куда записать результат")
	if !parse(fset, args, env.Stderr) {
		return 2
	}
	gm, ok := readFile("lint-config", *goMod, env.Stderr)
	if !ok {
		return 2
	}
	module, err := gomod.ModulePath(gm)
	if err != nil {
		fmt.Fprintf(env.Stderr, "lint-config: %s: %v\n", *goMod, err)
		return 2
	}
	p, ok := readOptional("lint-config", *platformFile, env.Stderr)
	if !ok {
		return 2
	}
	l, ok := readOptional("lint-config", *local, env.Stderr)
	if !ok {
		return 2
	}
	res, disabled, err := lintconfig.Build(lintconfig.Options{
		Platform: p, Local: l, PlatformFile: *platformFile, LocalFile: *local, ModulePath: module, PlatformPrefix: *platformPrefix, GoimportsPrefix: *goimports, Version: Version(),
	})
	if err != nil {
		fmt.Fprintf(env.Stderr, "lint-config: %v\n", err)
		if errors.Is(err, lintconfig.ErrInput) {
			return 2
		}
		return 1
	}
	if len(disabled) > 0 {
		fmt.Fprintf(env.Stderr, "lint-config: отключены правила профиля: %s\n", strings.Join(disabled, ", "))
	}
	if err := writeAtomic(*out, res); err != nil {
		fmt.Fprintf(env.Stderr, "lint-config: запись %v\n", err)
		return 2
	}
	return 0
}

// readOptional читает необязательный файл: nil — файла нет; false — ошибка чтения (напечатана).
func readOptional(cmd, path string, stderr io.Writer) ([]byte, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // путь задаёт вызывающий
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, true
	case err != nil:
		fmt.Fprintf(stderr, "%s: %s: %v\n", cmd, path, err)
		return nil, false
	}
	return b, true
}

// writeAtomic пишет файл 0644 через временный в том же каталоге: параллельные задачи не видят половину файла.
func writeAtomic(out string, res []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(out), "."+filepath.Base(out)+"-*")
	if err == nil {
		_, err = tmp.Write(res)
		if err == nil {
			// CreateTemp создаёт файл 0600; конфиг читают и другие пользователи (линтер в контейнере).
			err = tmp.Chmod(0o644)
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), out)
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", out, err)
	}
	return nil
}
