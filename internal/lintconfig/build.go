// Package lintconfig собирает .golangci.yml из встроенного эталона (два слоя), файла платформы
// .golangci.platform.yml и файла автора .golangci.local.yml.
package lintconfig

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a1exv1/go-platform-ci/golangci"
	"github.com/a1exv1/go-platform-ci/internal/yamlmerge"
)

// ErrInput — ошибка во входных данных (.golangci.platform.yml, .golangci.local.yml), а не запрет политики.
var ErrInput = errors.New("неверный файл")

// AllowedRules — правила depguard эталона, которые можно отключить через null (публичный контракт).
var AllowedRules = []string{"hygiene", "golden-di", "golden-config", "golden-grpc", "golden-logging"}

// PlatformGoimportsPrefix — goimports.local-prefixes для модулей платформы.
const PlatformGoimportsPrefix = "github.com/a1exv1/go-platform"

// PlatformRulePrefix — префикс правил depguard файла платформы: им не пересечься с local-* автора.
const PlatformRulePrefix = "platform-"

// Имена слоёв по умолчанию (для сообщений и заголовка).
const (
	DefaultPlatformFile = ".golangci.platform.yml"
	DefaultLocalFile    = ".golangci.local.yml"
)

// Options — входные данные сборки.
type Options struct {
	// Platform — содержимое файла платформы (.golangci.platform.yml): его пишет генератор шаблона
	// и перезаписывает при обновлении каркаса; nil — файла нет.
	Platform []byte
	// Local — содержимое файла автора (.golangci.local.yml); nil — файла нет.
	Local []byte
	// PlatformFile, LocalFile — имена файлов для сообщений; пусто — имена по умолчанию.
	PlatformFile, LocalFile string
	// ModulePath — путь модуля из go.mod рабочего каталога.
	ModulePath string
	// PlatformPrefix — префикс путей модулей платформы: им отключать правила нельзя.
	PlatformPrefix string
	// GoimportsPrefix — goimports.local-prefixes; пусто — PlatformGoimportsPrefix
	// для модуля платформы, иначе ModulePath.
	GoimportsPrefix string
	// Version — версия platform-ci для заголовка.
	Version string
}

var rulesPath = []string{"linters", "settings", "depguard", "rules"}

// layer — разобранный файл слоя.
type layer struct {
	file string
	doc  *yaml.Node
}

// inputError — ошибка во входном файле file.
func inputError(file string, err error) error {
	return fmt.Errorf("%w %s: %w", ErrInput, file, err)
}

// Build собирает .golangci.yml = hygiene ⊕ golden-path ⊕ goimports ⊕ платформа ⊕ автор и возвращает
// отключённые через null правила (по алфавиту). Правила depguard платформы — только platform-*,
// у автора этот префикс занят; одно имя в двух файлах — ошибка.
func Build(o Options) (out []byte, disabled []string, err error) {
	if o.PlatformFile == "" {
		o.PlatformFile = DefaultPlatformFile
	}
	if o.LocalFile == "" {
		o.LocalFile = DefaultLocalFile
	}
	var cfg yaml.Node
	for _, layer := range [][]byte{golangci.Hygiene, golangci.GoldenPath} {
		var n yaml.Node
		if err := yaml.Unmarshal(layer, &n); err != nil {
			return nil, nil, fmt.Errorf("встроенный эталон: %w", err)
		}
		if cfg.Kind == 0 {
			cfg = n
		} else if err := yamlmerge.Merge(&cfg, &n); err != nil {
			return nil, nil, fmt.Errorf("встроенный эталон: %w", err)
		}
	}

	platform := o.PlatformPrefix != "" && strings.HasPrefix(o.ModulePath, o.PlatformPrefix)
	prefix := o.GoimportsPrefix
	if prefix == "" {
		prefix = o.ModulePath
		if platform {
			prefix = PlatformGoimportsPrefix
		}
	}
	var imports yaml.Node
	if err := yaml.Unmarshal([]byte("formatters:\n  settings:\n    goimports:\n      local-prefixes: []\n"), &imports); err != nil {
		return nil, nil, fmt.Errorf("goimports: %w", err)
	}
	seq := yamlmerge.Get(&imports, "formatters", "settings", "goimports", "local-prefixes")
	seq.Style = 0
	seq.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: prefix}}
	if err := yamlmerge.Merge(&cfg, &imports); err != nil {
		return nil, nil, fmt.Errorf("goimports: %w", err)
	}

	var pl, local layer
	for _, l := range []struct {
		data []byte
		dst  *layer
		file string
	}{{o.Platform, &pl, o.PlatformFile}, {o.Local, &local, o.LocalFile}} {
		l.dst.file = l.file
		if l.data == nil {
			continue
		}
		doc, err := yamlmerge.Load(l.data)
		if err != nil {
			return nil, nil, inputError(l.file, err)
		}
		l.dst.doc = doc
	}
	if err := checkRuleNames(pl, local); err != nil {
		return nil, nil, err
	}
	for _, l := range []layer{pl, local} {
		if l.doc == nil {
			continue
		}
		r, _ := yamlmerge.Root(l.doc)
		if r == nil {
			continue
		}
		names, err := takeNulls(r, l.file)
		if err != nil {
			return nil, nil, err
		}
		if len(names) > 0 && platform {
			return nil, nil, fmt.Errorf("модуль платформы %s не может отключать правила эталона (%s): убери null из %s",
				o.ModulePath, strings.Join(names, ", "), l.file)
		}
		disabled = append(disabled, names...)
		if err := yamlmerge.Merge(&cfg, l.doc); err != nil {
			return nil, nil, inputError(l.file, err)
		}
	}
	slices.Sort(disabled)
	disabled = slices.Compact(disabled)

	if rules := yamlmerge.Get(&cfg, rulesPath...); rules != nil {
		for _, r := range disabled {
			yamlmerge.Remove(rules, r)
		}
		if len(rules.Content) == 0 {
			// depguard без правил по умолчанию разрешает только стандартную библиотеку: выключаем линтер.
			yamlmerge.Remove(yamlmerge.Get(&cfg, "linters", "settings"), "depguard")
			if en := yamlmerge.Get(&cfg, "linters", "enable"); en != nil {
				en.Content = slices.DeleteFunc(en.Content, func(n *yaml.Node) bool { return n.Value == "depguard" })
			}
		}
	}

	// В заголовке — только прочитанные файлы и без каталога: результат не зависит от того, как переданы пути.
	sources := "встроенного эталона go-platform-ci"
	var files []string
	for _, l := range []layer{pl, local} {
		if l.doc != nil {
			files = append(files, filepath.Base(l.file))
		}
	}
	if len(files) > 0 {
		sources += ", " + strings.Join(files, " и ")
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Сгенерировано platform-ci lint-config %s из %s. Не редактировать.\n", o.Version, sources)
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&cfg); err != nil {
		return nil, nil, fmt.Errorf("запись YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, nil, fmt.Errorf("запись YAML: %w", err)
	}
	return b.Bytes(), disabled, nil
}

// checkRuleNames проверяет имена правил depguard слоёв (doc == nil — файла нет): в файле платформы
// новые правила только platform-* (null правил эталона проверяет takeNulls), у автора platform-* занят,
// одно имя в двух файлах — конфликт.
func checkRuleNames(pl, local layer) error {
	if pl.doc != nil && local.doc != nil {
		if c := yamlmerge.Common(pl.doc, local.doc, rulesPath...); len(c) > 0 {
			return fmt.Errorf("%w: правило depguard %s задано и в %s, и в %s: правила автора — с префиксом local-, переименуйте",
				ErrInput, strings.Join(c, ", "), pl.file, local.file)
		}
	}
	if pl.doc != nil {
		rules := yamlmerge.Get(pl.doc, rulesPath...)
		for _, k := range yamlmerge.Keys(pl.doc, rulesPath...) {
			if strings.HasPrefix(k, PlatformRulePrefix) || isNull(yamlmerge.Get(rules, k)) {
				continue
			}
			return fmt.Errorf("%w %s: правило depguard %s: имена правил файла платформы — с префиксом %s (правила эталона он только отключает через null)",
				ErrInput, pl.file, k, PlatformRulePrefix)
		}
	}
	if local.doc != nil {
		for _, k := range yamlmerge.Keys(local.doc, rulesPath...) {
			if strings.HasPrefix(k, PlatformRulePrefix) {
				return fmt.Errorf("%w %s: правило depguard %s: префикс %s — для файла платформы, правила автора — с префиксом local-",
					ErrInput, local.file, k, PlatformRulePrefix)
			}
		}
	}
	return nil
}

// takeNulls убирает из слоя local ключи linters.settings.depguard.rules.<имя>: null и возвращает имена.
// null в любом другом месте или на неизвестном имени — ошибка.
func takeNulls(local *yaml.Node, file string) ([]string, error) {
	rules := yamlmerge.Get(local, rulesPath...)
	var names []string
	if rules != nil && rules.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(rules.Content); i += 2 {
			k, v := rules.Content[i], rules.Content[i+1]
			if !isNull(v) {
				continue
			}
			if !slices.Contains(AllowedRules, k.Value) {
				return nil, nullError(file, "linters.settings.depguard.rules."+k.Value)
			}
			names = append(names, k.Value)
		}
		for _, n := range names {
			yamlmerge.Remove(rules, n)
		}
	}
	if p := findNull(local, ""); p != "" {
		return nil, nullError(file, p)
	}
	slices.Sort(names)
	return names, nil
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

// findNull — путь первого null в дереве или "".
func findNull(n *yaml.Node, path string) string {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			p := strings.TrimPrefix(path+"."+n.Content[i].Value, ".")
			if isNull(n.Content[i+1]) {
				return p
			}
			if r := findNull(n.Content[i+1], p); r != "" {
				return r
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			p := fmt.Sprintf("%s[%d]", path, i)
			if isNull(c) {
				return p
			}
			if r := findNull(c, p); r != "" {
				return r
			}
		}
	}
	return ""
}

func nullError(file, path string) error {
	return fmt.Errorf("%w %s: null у ключа %s (пустое значение — тоже null); null отключает только правила эталона linters.settings.depguard.rules.<имя>, допустимые имена: %s",
		ErrInput, file, path, strings.Join(AllowedRules, ", "))
}
