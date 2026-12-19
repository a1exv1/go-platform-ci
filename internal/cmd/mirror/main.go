// Command mirror — внутренний инструмент репозитория ci: отправка main и тегов выпуска в зеркало
// на gitlab.com и сверка тега на обоих хостингах. Не часть platform-ci; вызывается через task
// mirror-push и mirror-verify.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/a1exv1/go-platform-ci/internal/gitremote"
	"github.com/a1exv1/go-platform-ci/internal/mirror"
)

func main() {
	// SIGINT/SIGTERM прерывают git, и отложенное удаление файлов ключа успевает выполниться.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("нужна подкоманда: push или verify")
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "push":
		url := fs.String("url", "", "ssh-адрес зеркала")
		ref := fs.String("ref", "", "refs/heads/main или refs/tags/vX.Y.Z")
		if err := fs.Parse(args[1:]); err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
		if *url == "" || *ref == "" {
			return fmt.Errorf("push: нужны --url и --ref")
		}
		if err := mirror.Push(ctx, mirror.Deps{Run: gitremote.Git, Getenv: os.Getenv}, *url, *ref); err != nil {
			return fmt.Errorf("push: %w", err)
		}
		return nil
	case "verify":
		tag := fs.String("tag", "", "тег vX.Y.Z")
		source := fs.String("source", "", "https-адрес GitHub")
		mir := fs.String("mirror", "", "https-адрес зеркала")
		if err := fs.Parse(args[1:]); err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
		if *tag == "" || *source == "" || *mir == "" {
			return fmt.Errorf("verify: нужны --tag, --source и --mirror")
		}
		if err := mirror.Verify(ctx, gitremote.Git, *tag, *source, *mir); err != nil {
			return fmt.Errorf("verify: %w", err)
		}
		return nil
	}
	return fmt.Errorf("неизвестная подкоманда %q: push или verify", args[0])
}
