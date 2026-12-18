// Package image готовит сборку образа ko: главный пакет, версия сборки, репозиторий образа, метки OCI,
// ko.yaml и аргументы ko, а после сборки — разбор ссылки на образ. Запуск ko — снаружи (подкоманда image).
package image

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
)

// Options — входы сборки (переменные задачи image).
type Options struct {
	// Dir — каталог модуля (где ./cmd/).
	Dir string
	// Main — главный пакет; пусто — единственный каталог в ./cmd/.
	Main string
	// BuildinfoPackage — пакет, в version и commit которого ldflags пишут версию и коммит.
	BuildinfoPackage string
	// Version, Commit — перекрывают вычисленные.
	Version, Commit string
	// Repo — репозиторий образа целиком; перекрывает Name и значение хостинга.
	Repo string
	// Name — имя образа: на GitHub — после ghcr.io/<owner>/, на GitLab — дописывается к CI_REGISTRY_IMAGE.
	Name string
	// Push — опубликовать (true) или загрузить в локальный Docker (false).
	Push bool
	// BaseImage — базовый образ ko.
	BaseImage string
	// KoArgs — дополнительные аргументы ko build.
	KoArgs []string
}

// Git — сведения о рабочей копии для сборки вне CI.
type Git interface {
	// Describe — git describe --tags --always --dirty или "".
	Describe() string
	// Head — SHA HEAD или "".
	Head() string
}

// Build — план сборки.
type Build struct {
	Main, Version, Commit, Repo string
	Push                        bool
	// Args — аргументы ko после «build».
	Args []string
	// Env — переменные окружения ko (KO_DOCKER_REPO, значения ldflags).
	Env []string
	// KoYAML — содержимое ko.yaml.
	KoYAML []byte
}

var (
	namePart  = `[a-z0-9]+(?:[._-][a-z0-9]+)*`
	nameRe    = regexp.MustCompile(`^` + namePart + `(?:/` + namePart + `)*$`)
	badTagRe  = regexp.MustCompile(`[^A-Za-z0-9_.-]`)
	digestRe  = regexp.MustCompile(`^(.+?)(?::[^@/]+)?@(sha256:[0-9a-f]{64})$`)
	shortSHAN = 7
)

// Sanitize приводит строку к тегу образа: символы вне [A-Za-z0-9_.-] заменяются на -, ведущие . и -
// отбрасываются, длина — не больше n.
func Sanitize(s string, n int) string {
	s = strings.TrimLeft(badTagRe.ReplaceAllString(s, "-"), ".-")
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// Plan строит план сборки по входам и окружению CI.
func Plan(o Options, e cienv.Env, git Git) (Build, error) {
	main, err := mainPackage(o.Dir, o.Main)
	if err != nil {
		return Build{}, err
	}
	b := Build{Main: main, Push: o.Push}

	b.Commit = o.Commit
	if b.Commit == "" {
		b.Commit = e.SHA
	}
	if b.Commit == "" {
		b.Commit = git.Head()
	}
	if b.Commit == "" {
		b.Commit = "unknown"
	}

	b.Version = o.Version
	if b.Version == "" {
		b.Version = buildVersion(e, b.Commit, git)
	}
	if !ciout.ValidValue(b.Version) || Sanitize(b.Version, 128) != b.Version || b.Version == "" {
		return Build{}, fmt.Errorf("версия сборки %q не годится в тег образа: [A-Za-z0-9_.-], не с . или -, до 128 символов", b.Version)
	}

	if b.Repo, err = repository(o, e, main); err != nil {
		return Build{}, err
	}

	b.Args = []string{"build", "--bare"}
	if !o.Push && b.Repo != "ko.local" && !strings.HasPrefix(b.Repo, "ko.local/") {
		// Для ko.local/... ko загружает в Docker сам (а на --local печатает предупреждение), для прочих нужен --local.
		b.Args = append(b.Args, "--local")
	}
	b.Args = append(b.Args, "--tags="+b.Version)
	labels := map[string]string{"org.opencontainers.image.revision": b.Commit, "org.opencontainers.image.version": b.Version}
	if u := e.RepoURL(); u != "" {
		// Метка source связывает пакет ghcr.io с репозиторием (видимость и права пакета).
		labels["org.opencontainers.image.source"] = u
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.Args = append(b.Args, "--image-label="+k+"="+labels[k])
	}
	b.Args = append(append(b.Args, o.KoArgs...), main)

	if o.BuildinfoPackage == "" {
		return Build{}, errors.New("не задан пакет buildinfo (BUILDINFO_PACKAGE)")
	}
	// Значения ldflags ko подставляет сам из окружения ({{.Env.…}}), в ko.yaml их нет.
	b.Env = []string{"KO_DOCKER_REPO=" + b.Repo, "VERSION=" + b.Version, "COMMIT=" + b.Commit, "BUILDINFO_PACKAGE=" + o.BuildinfoPackage, "CGO_ENABLED=0"}
	b.KoYAML = []byte("# Сгенерировано platform-ci image. Не редактировать.\n" +
		"defaultBaseImage: " + o.BaseImage + "\n" +
		"builds:\n" +
		"  - id: main\n" +
		"    main: '" + main + "'\n" +
		"    ldflags:\n" +
		"      - -s\n" +
		"      - -w\n" +
		"      - '-X {{.Env.BUILDINFO_PACKAGE}}.version={{.Env.VERSION}}'\n" +
		"      - '-X {{.Env.BUILDINFO_PACKAGE}}.commit={{.Env.COMMIT}}'\n")
	return b, nil
}

// mainPackage — главный пакет: явный (без завершающих /) или единственный каталог в ./cmd/.
func mainPackage(dir, main string) (string, error) {
	if main == "" {
		entries, err := os.ReadDir(filepath.Join(dir, "cmd"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("каталог ./cmd/: %w", err)
		}
		var dirs []string
		for _, en := range entries {
			if en.IsDir() {
				dirs = append(dirs, en.Name())
			}
		}
		if len(dirs) != 1 {
			return "", fmt.Errorf("в ./cmd/ каталогов: %d, а нужен ровно один; задайте главный пакет: task image MAIN_PACKAGE=./cmd/<имя>", len(dirs))
		}
		return "./cmd/" + dirs[0], nil
	}
	main = strings.TrimRight(main, "/")
	if main == "" || strings.ContainsAny(main, "'\n\r") {
		return "", errors.New("недопустимый MAIN_PACKAGE (пустой, с ' или переводом строки)")
	}
	return main, nil
}

// buildVersion: тег — его имя; ветка — <ветка>-<7 символов SHA>; вне CI — git describe.
func buildVersion(e cienv.Env, commit string, git Git) string {
	short := commit
	if len(short) > shortSHAN {
		short = short[:shortSHAN]
	}
	switch {
	case e.Tag != "":
		return Sanitize(e.Tag, 128)
	case e.Host != "local":
		if br := Sanitize(e.Branch, 100); br != "" {
			return br + "-" + short
		}
		return "build-" + short
	default:
		if d := Sanitize(git.Describe(), 128); d != "" {
			return d
		}
		return "dev"
	}
}

// repository — Repo; иначе по хостингу с Name; иначе ko.local/<пакет>.
func repository(o Options, e cienv.Env, main string) (string, error) {
	if o.Repo != "" {
		return o.Repo, nil
	}
	name := strings.ToLower(o.Name)
	if name != "" && !nameRe.MatchString(name) {
		return "", fmt.Errorf("имя образа %q: строчные буквы, цифры, . _ - и /, например my-service", o.Name)
	}
	switch {
	case e.Host == "github" && e.RegistryImage != "":
		if name == "" {
			return e.RegistryImage, nil
		}
		owner, _, _ := strings.Cut(strings.TrimPrefix(e.RegistryImage, "ghcr.io/"), "/")
		return "ghcr.io/" + owner + "/" + name, nil
	case e.Host == "gitlab" && e.RegistryImage != "":
		if name == "" {
			return e.RegistryImage, nil
		}
		return e.RegistryImage + "/" + name, nil
	case o.Push:
		return "", errors.New("при PUSH=true задайте IMAGE_REPO, например <реестр>/<владелец>/<образ>")
	case name != "":
		return "ko.local/" + name, nil
	default:
		return "ko.local/" + filepath.Base(main), nil
	}
}

// ParseRef — рабочая ссылка на образ из последней непустой строки вывода ko. При публикации —
// <repo>@sha256:<digest> (тег перед digest отбрасывается; репозиторий должен совпасть с Repo),
// иначе — ссылка, которую ko выдал для локального Docker. Значение должно годиться для *.env.
func (b Build) ParseRef(out string) (string, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	ref := strings.TrimSpace(lines[len(lines)-1])
	if ref == "" {
		return "", errors.New("ko не напечатал ссылку на образ")
	}
	if b.Push {
		m := digestRe.FindStringSubmatch(ref)
		if m == nil || m[1] != b.Repo {
			return "", fmt.Errorf("ko не вернул ссылку %s…@sha256:…, получено %q", b.Repo, ref)
		}
		ref = m[1] + "@" + m[2]
	}
	if !ciout.ValidValue(ref) {
		return "", fmt.Errorf("ссылка на образ %q вне набора символов .ci-out/*.env", ref)
	}
	return ref, nil
}
