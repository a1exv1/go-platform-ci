package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
	"github.com/a1exv1/go-platform-ci/internal/image"
)

// runTool запускает инструмент (go run <пакет>@<версия> …) с дополнительным окружением; stdout
// возвращается и одновременно печатается, stderr идёт как есть. Подменяется в тестах.
var runTool = func(ctx context.Context, env []string, stdout, stderr io.Writer, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // инструмент и аргументы задаёт platform-ci, не оболочка
	cmd.Env = append(os.Environ(), env...)
	var buf bytes.Buffer
	cmd.Stdout = io.MultiWriter(&buf, stdout)
	cmd.Stderr = stderr
	err := cmd.Run()
	return buf.Bytes(), err
}

// localGit — сведения о рабочей копии для сборки вне CI.
type localGit struct{ ctx context.Context }

func (g localGit) Describe() string {
	out, err := gitRun(g.ctx, nil, "describe", "--tags", "--always", "--dirty")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (g localGit) Head() string { return gitHead(g.ctx) }

func runImage(ctx context.Context, args []string, env Env) int {
	const cmd = "image"
	ci := cienv.Detect(env.Getenv)
	fs := newFlags(cmd, env.Stderr)
	var o image.Options
	o.Dir = "."
	fs.StringVar(&o.Main, "main", "", "главный пакет; пусто — единственный каталог в ./cmd/")
	fs.StringVar(&o.BuildinfoPackage, "buildinfo-package", "github.com/a1exv1/go-platform-core/buildinfo", "пакет для ldflags version и commit")
	fs.StringVar(&o.Version, "version", "", "версия сборки; пусто — тег или <ветка>-<7 символов SHA> (вне CI — git describe)")
	fs.StringVar(&o.Commit, "commit", "", "коммит; пусто — из окружения CI или HEAD")
	fs.StringVar(&o.Repo, "repo", "", "репозиторий образа целиком; пусто — по хостингу (ghcr.io/<owner>/<имя>, CI_REGISTRY_IMAGE) или ko.local/<пакет>")
	fs.StringVar(&o.Name, "name", "", "имя образа: на GitHub — после ghcr.io/<owner>/, на GitLab — после CI_REGISTRY_IMAGE/")
	fs.BoolVar(&o.Push, "push", false, "опубликовать (иначе — загрузить в локальный Docker)")
	fs.StringVar(&o.BaseImage, "base-image", "gcr.io/distroless/static-debian13:nonroot", "базовый образ")
	koVersion := fs.String("ko-version", "", "версия ko для go run (обязательно)")
	koArgs := fs.String("ko-args", "", "дополнительные аргументы ko build через пробел")
	envFile := fs.String("env", ciout.Dir+"/image.env", "куда записать image.env")
	summary := fs.String("summary", ciout.Dir+"/summary/image.md", "куда записать сводку Markdown")
	if !parse(fs, args, env.Stderr) {
		return 2
	}
	if *koVersion == "" {
		fail(env, cmd, "укажите --ko-version")
		return 2
	}
	if err := ciout.Remove(*envFile, *summary); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	o.KoArgs = strings.Fields(*koArgs)
	b, err := image.Plan(o, ci, localGit{ctx})
	if err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	koYAML := filepath.Join(".bin", "ko.yaml")
	if err := ciout.WriteFile(koYAML, b.KoYAML); err != nil {
		fail(env, cmd, "ko.yaml не записан: %v", err)
		return 2
	}
	toolEnv := append([]string{"KO_CONFIG_PATH=" + koYAML}, b.Env...)
	out, err := runTool(ctx, toolEnv, env.Stdout, env.Stderr, "go", append([]string{"run", "github.com/google/ko@" + *koVersion}, b.Args...)...)
	if err != nil {
		fail(env, cmd, "ko build не удался: %v", err)
		return 1
	}
	ref, err := b.ParseRef(string(out))
	if err != nil {
		fail(env, cmd, "%v", err)
		return 1
	}
	if err := ciout.WriteEnv(*envFile, [][2]string{
		{"PLATFORM_CI_IMAGE", ref},
		{"PLATFORM_CI_IMAGE_TAG", b.Version},
		{"PLATFORM_CI_BUILD_VERSION", b.Version},
		{"PLATFORM_CI_PUSHED", strconv.FormatBool(b.Push)},
	}); err != nil {
		fail(env, cmd, "%v", err)
		return 2
	}
	text := fmt.Sprintf("### image: собран %s, не опубликован\n", ref)
	if b.Push {
		text = fmt.Sprintf("### image: опубликован %s (тег %s)\n", ref, b.Version)
	}
	return writeSummary(env, cmd, *summary, text)
}
