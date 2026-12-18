package lintconfig

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a1exv1/go-platform-ci/golangci"
)

// ErrInput — ошибка во входных данных (.golangci.local.yml), а не запрет политики.
var ErrInput = errors.New("неверный .golangci.local.yml")

// AllowedRules — правила depguard эталона, которые можно отключить через null (публичный контракт).
var AllowedRules = []string{"hygiene", "golden-di", "golden-config", "golden-grpc", "golden-logging"}

// PlatformGoimportsPrefix — goimports.local-prefixes для модулей платформы.
const PlatformGoimportsPrefix = "github.com/a1exv1/go-platform"

// Options — входные данные сборки.
type Options struct {
	// Local — содержимое .golangci.local.yml; nil — файла нет.
	Local []byte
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

// Build собирает .golangci.yml = hygiene ⊕ golden-path ⊕ goimports ⊕ local и возвращает
// отключённые через null правила (по алфавиту).
func Build(o Options) (out []byte, disabled []string, err error) {
	var cfg yaml.Node
	for _, layer := range [][]byte{golangci.Hygiene, golangci.GoldenPath} {
		var n yaml.Node
		if err := yaml.Unmarshal(layer, &n); err != nil {
			return nil, nil, fmt.Errorf("встроенный эталон: %w", err)
		}
		if cfg.Kind == 0 {
			cfg = n
		} else if err := Merge(&cfg, &n); err != nil {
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
	seq := get(imports.Content[0], "formatters", "settings", "goimports", "local-prefixes")
	seq.Style = 0
	seq.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: prefix}}
	if err := Merge(&cfg, &imports); err != nil {
		return nil, nil, err
	}

	if o.Local != nil {
		var local yaml.Node
		if err := yaml.Unmarshal(o.Local, &local); err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrInput, err)
		}
		lr, err := root(&local)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrInput, err)
		}
		if lr != nil {
			if disabled, err = takeNulls(lr); err != nil {
				return nil, nil, err
			}
			if len(disabled) > 0 && platform {
				return nil, nil, fmt.Errorf("модуль платформы %s не может отключать правила эталона (%s): убери null из .golangci.local.yml",
					o.ModulePath, strings.Join(disabled, ", "))
			}
			if err := Merge(&cfg, &local); err != nil {
				return nil, nil, fmt.Errorf("%w: %w", ErrInput, err)
			}
		}
	}

	top, _ := root(&cfg)
	if rules := get(top, rulesPath...); rules != nil {
		for _, r := range disabled {
			remove(rules, r)
		}
		if len(rules.Content) == 0 {
			// depguard без правил по умолчанию разрешает только стандартную библиотеку: выключаем линтер.
			remove(get(top, "linters", "settings"), "depguard")
			if en := get(top, "linters", "enable"); en != nil {
				en.Content = slices.DeleteFunc(en.Content, func(n *yaml.Node) bool { return n.Value == "depguard" })
			}
		}
	}

	var b bytes.Buffer
	fmt.Fprintf(&b, "# Сгенерировано platform-ci lint-config %s из встроенного эталона go-platform-ci и .golangci.local.yml. Не редактировать.\n", o.Version)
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

// takeNulls убирает из local ключи linters.settings.depguard.rules.<имя>: null и возвращает имена.
// null в любом другом месте или на неизвестном имени — ошибка.
func takeNulls(local *yaml.Node) ([]string, error) {
	rules := get(local, rulesPath...)
	var names []string
	if rules != nil && rules.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(rules.Content); i += 2 {
			k, v := rules.Content[i], rules.Content[i+1]
			if !isNull(v) {
				continue
			}
			if !slices.Contains(AllowedRules, k.Value) {
				return nil, nullError("linters.settings.depguard.rules." + k.Value)
			}
			names = append(names, k.Value)
		}
		for _, n := range names {
			remove(rules, n)
		}
	}
	if p := findNull(local, ""); p != "" {
		return nil, nullError(p)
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

func nullError(path string) error {
	return fmt.Errorf("%w: null у ключа %s (пустое значение — тоже null); null отключает только правила эталона linters.settings.depguard.rules.<имя>, допустимые имена: %s",
		ErrInput, path, strings.Join(AllowedRules, ", "))
}
