package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/gomod"
	"github.com/a1exv1/go-platform-ci/internal/lintconfig"
)

func runLintConfig(_ context.Context, args []string, env Env) int {
	fset := newFlags("lint-config", env.Stderr)
	local := fset.String("local", ".golangci.local.yml", "локальные дополнения; файла может не быть")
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
	l, err := os.ReadFile(*local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		l = nil
	case err != nil:
		fmt.Fprintf(env.Stderr, "lint-config: %s: %v\n", *local, err)
		return 2
	}
	res, disabled, err := lintconfig.Build(lintconfig.Options{
		Local: l, ModulePath: module, PlatformPrefix: *platformPrefix, GoimportsPrefix: *goimports, Version: Version(),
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
	// Запись через временный файл: параллельные задачи не видят половину конфига.
	tmp, err := os.CreateTemp(filepath.Dir(*out), ".golangci-*.yml")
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
			err = os.Rename(tmp.Name(), *out)
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "lint-config: запись %s: %v\n", *out, err)
		return 2
	}
	return 0
}
