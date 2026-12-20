// Package archconfig собирает .go-arch-lint.yml из файла платформы (.go-arch-lint.platform.yml, его
// пишет генератор шаблона) и необязательного файла автора сервиса (.go-arch-lint.local.yml).
// Слияние — yamlmerge.Merge, как у lint-config: словари вглубь, списки дописываются, скаляры автора
// перекрывают. Компоненты и вендоры платформы автор не переопределяет (конфликт имён), версию схемы — тоже.
package archconfig

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a1exv1/go-platform-ci/internal/yamlmerge"
)

// ErrInput — ошибка во входных файлах.
var ErrInput = errors.New("неверный файл")

// Имена файлов по умолчанию.
const (
	DefaultPlatformFile = ".go-arch-lint.platform.yml"
	DefaultLocalFile    = ".go-arch-lint.local.yml"
	DefaultOutFile      = ".go-arch-lint.yml"
)

// uniqueSections — словари, имена в которых не должны совпадать у платформы и автора.
var uniqueSections = []string{"components", "vendors"}

// Options — входные данные сборки.
type Options struct {
	// Platform — содержимое файла платформы (обязательно).
	Platform []byte
	// Local — содержимое файла автора; nil — файла нет.
	Local []byte
	// PlatformFile, LocalFile — имена файлов для сообщений и заголовка; пусто — имена по умолчанию.
	PlatformFile, LocalFile string
	// Version — версия platform-ci для заголовка.
	Version string
}

// Build возвращает собранный .go-arch-lint.yml.
func Build(o Options) ([]byte, error) {
	if o.PlatformFile == "" {
		o.PlatformFile = DefaultPlatformFile
	}
	if o.LocalFile == "" {
		o.LocalFile = DefaultLocalFile
	}
	cfg, err := yamlmerge.Load(o.Platform)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrInput, o.PlatformFile, err)
	}
	if r, _ := yamlmerge.Root(cfg); r == nil {
		return nil, fmt.Errorf("%w %s: файл пуст", ErrInput, o.PlatformFile)
	}
	if err := noNull(cfg, o.PlatformFile); err != nil {
		return nil, err
	}
	// В заголовке — имена файлов без каталога: результат не зависит от того, как переданы пути.
	sources := filepath.Base(o.PlatformFile)
	if o.Local != nil {
		local, err := yamlmerge.Load(o.Local)
		if err != nil {
			return nil, fmt.Errorf("%w %s: %w", ErrInput, o.LocalFile, err)
		}
		if err := noNull(local, o.LocalFile); err != nil {
			return nil, err
		}
		for _, sec := range uniqueSections {
			if c := yamlmerge.Common(cfg, local, sec); len(c) > 0 {
				return nil, fmt.Errorf("%w: %s %s заданы и в %s, и в %s: автор добавляет свои имена, а не переопределяет имена платформы",
					ErrInput, sec, strings.Join(c, ", "), o.PlatformFile, o.LocalFile)
			}
		}
		if yamlmerge.Get(local, "version") != nil {
			return nil, fmt.Errorf("%w %s: version задаёт только %s", ErrInput, o.LocalFile, o.PlatformFile)
		}
		if err := yamlmerge.Merge(cfg, local); err != nil {
			return nil, fmt.Errorf("%w %s: %w", ErrInput, o.LocalFile, err)
		}
		sources += " и " + filepath.Base(o.LocalFile)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Сгенерировано platform-ci arch-config %s из %s. Не редактировать.\n", o.Version, sources)
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, fmt.Errorf("запись YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("запись YAML: %w", err)
	}
	return b.Bytes(), nil
}

// noNull — null (в том числе пустое значение) запрещён: при слиянии он заменил бы раздел платформы целиком.
func noNull(doc *yaml.Node, file string) error {
	if p := yamlmerge.FindNull(doc, ""); p != "" {
		return fmt.Errorf("%w %s: null у ключа %s (пустое значение — тоже null): уберите ключ или задайте значение", ErrInput, file, p)
	}
	return nil
}
