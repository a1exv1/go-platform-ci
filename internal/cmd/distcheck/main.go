// Command distcheck — внутренний инструмент репозитория ci: проверка бинарников выпуска platform-ci
// в каталоге dist до публикации. Не часть platform-ci; вызывается задачей dist-check.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/a1exv1/go-platform-ci/internal/distcheck"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("distcheck", flag.ContinueOnError)
	dir := fs.String("dir", "dist", "каталог с бинарниками и checksums.txt")
	version := fs.String("version", "", "ожидаемая версия vX.Y.Z")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("флаги: %w", err)
	}
	if *version == "" || fs.NArg() != 0 {
		return fmt.Errorf("нужен --version, позиционных аргументов нет")
	}
	if err := distcheck.Check(*dir, *version, runtime.GOOS, runtime.GOARCH, runVersion); err != nil {
		return fmt.Errorf("%s: %w", *dir, err)
	}
	fmt.Printf("%s: четыре бинарника %s проверены\n", *dir, *version)
	return nil
}

// runVersion запускает «<бинарник> version» и возвращает stdout.
func runVersion(path string) (string, error) {
	//nolint:gosec // путь — бинарник платформы раннера из каталога dist, аргумент фиксирован
	out, err := exec.CommandContext(context.Background(), path, "version").Output()
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		return "", fmt.Errorf("%w: %s", err, ee.Stderr)
	}
	return string(out), err
}
