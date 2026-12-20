package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

// bufConfigs — файлы, по которым видно, что в модуле есть proto (buf.work.yaml — рабочая область buf v1).
var bufConfigs = []string{"buf.yaml", "buf.work.yaml"}

// runProtoLint — buf lint в рабочем каталоге. Нет ни одного .proto (отслеживаемого или нового,
// не игнорируемого) и нет buf.yaml — сервис без proto, проверка пропускается со строкой и
// уведомлением. buf.yaml без .proto — ошибка конфигурации: buf.yaml объявляет proto в сервисе,
// и молчаливый пропуск скрыл бы случайно удалённые или не добавленные файлы.
func runProtoLint(ctx context.Context, args []string, env Env) int {
	const cmd = "proto-lint"
	ci := cienv.Detect(env.Getenv)
	fset := newFlags(cmd, env.Stderr)
	if !parse(fset, args, env.Stderr) {
		return 2
	}
	if fset.NArg() != 0 {
		fail(env, cmd, "лишние аргументы: %s", strings.Join(fset.Args(), " "))
		return 2
	}
	out, err := gitRun(ctx, nil, "ls-files", "--cached", "--others", "--exclude-standard", "--", "*.proto")
	if err != nil {
		fail(env, cmd, "список .proto (git ls-files): %v", err)
		return 2
	}
	// Индекс git может помнить файл, удалённый с диска без git rm: считаются только существующие.
	hasProto := false
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f == "" {
			continue
		}
		if _, err := os.Stat(f); err == nil {
			hasProto = true
			break
		}
	}
	config := ""
	for _, f := range bufConfigs {
		_, err := os.Stat(f)
		if err == nil {
			config = f
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			fail(env, cmd, "%s: %v", f, err)
			return 2
		}
	}
	switch {
	case !hasProto && config == "":
		skip := "нет .proto и buf.yaml — сервис без proto, проверка пропущена"
		fmt.Fprintf(env.Stdout, "%s: %s\n", cmd, skip)
		if l := ci.NoticeLine(cmd, skip); l != "" {
			fmt.Fprintln(env.Stdout, l)
		}
		return 0
	case !hasProto:
		fail(env, cmd, "есть %s, но нет ни одного .proto: сервис без proto не держит %s — удалите его; иначе добавьте .proto в git", config, config)
		return 1
	}
	buf, err := toolCommand(ctx, env, "buf")
	if err != nil {
		fail(env, cmd, "%v", err)
		return toolExitCode(err)
	}
	if _, err := runTool(ctx, nil, env.Stdout, env.Stderr, buf[0], append(buf[1:], "lint")...); err != nil {
		fail(env, cmd, "buf lint: %v", err)
		return 1
	}
	return 0
}
