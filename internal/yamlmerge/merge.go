// Package yamlmerge сливает слои YAML-конфигов: эталон, файл платформы и файл автора.
// Одна функция слияния для lint-config и arch-config.
//
// Правила Merge (как yq «. *+»):
//   - словарь со словарём сливается вглубь, ключ за ключом;
//   - список со списком — элементы src дописываются в конец dst, повторы не убираются;
//   - всё остальное (скаляр, смена типа, null) перекрывается значением из src.
//
// Конфликт имён (одно и то же имя в двух слоях там, где перекрытие запрещено) Merge не
// ищет: это решает вызывающий через Common до слияния.
package yamlmerge

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Load разбирает документ YAML; корень — словарь или пустой документ.
func Load(data []byte) (*yaml.Node, error) {
	var n yaml.Node
	if err := yaml.Unmarshal(data, &n); err != nil {
		return nil, fmt.Errorf("разбор YAML: %w", err)
	}
	if _, err := Root(&n); err != nil {
		return nil, err
	}
	return &n, nil
}

// Root возвращает корневой словарь документа; nil — документ пуст.
func Root(n *yaml.Node) (*yaml.Node, error) {
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil, nil
		}
		n = n.Content[0]
	}
	if n.Kind == 0 {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, errors.New("корень YAML должен быть словарём")
	}
	return n, nil
}

// Merge дописывает src в dst (правила — в описании пакета).
func Merge(dst, src *yaml.Node) error {
	s, err := Root(src)
	if err != nil || s == nil {
		return err
	}
	d, err := Root(dst)
	if err != nil {
		return err
	}
	if d == nil {
		*dst = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{s}}
		return nil
	}
	mergeMap(d, s)
	return nil
}

func mergeMap(d, s *yaml.Node) {
	for i := 0; i+1 < len(s.Content); i += 2 {
		k, v := s.Content[i], s.Content[i+1]
		j := Index(d, k.Value)
		if j < 0 {
			d.Content = append(d.Content, k, v)
			continue
		}
		cur := d.Content[j+1]
		switch {
		case cur.Kind == yaml.MappingNode && v.Kind == yaml.MappingNode:
			mergeMap(cur, v)
		case cur.Kind == yaml.SequenceNode && v.Kind == yaml.SequenceNode:
			cur.Content = append(cur.Content, v.Content...)
		default:
			d.Content[j+1] = v
		}
	}
}

// Index — позиция ключа в словаре или -1.
func Index(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// Get спускается по ключам словарей от корня документа или узла; nil — пути нет.
func Get(n *yaml.Node, path ...string) *yaml.Node {
	if n != nil && n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		n = n.Content[0]
	}
	for _, k := range path {
		if n == nil || n.Kind != yaml.MappingNode {
			return nil
		}
		i := Index(n, k)
		if i < 0 {
			return nil
		}
		n = n.Content[i+1]
	}
	return n
}

// Remove удаляет ключ из словаря.
func Remove(m *yaml.Node, key string) {
	if i := Index(m, key); i >= 0 {
		m.Content = append(m.Content[:i], m.Content[i+2:]...)
	}
}

// Keys — ключи словаря по пути в порядке документа; nil — пути нет или там не словарь.
func Keys(n *yaml.Node, path ...string) []string {
	m := Get(n, path...)
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	var keys []string
	for i := 0; i+1 < len(m.Content); i += 2 {
		keys = append(keys, m.Content[i].Value)
	}
	return keys
}

// Common — ключи словаря по пути, которые есть и в a, и в b (в порядке a): конфликт имён слоёв.
func Common(a, b *yaml.Node, path ...string) []string {
	in := map[string]bool{}
	for _, k := range Keys(b, path...) {
		in[k] = true
	}
	var out []string
	for _, k := range Keys(a, path...) {
		if in[k] {
			out = append(out, k)
		}
	}
	return out
}

// IsNull — узел null (в том числе пустое значение и ~).
func IsNull(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

// FindNull — путь первого null в дереве (ключи через точку, элементы списков — [i]) или "".
// null при слиянии заменил бы значение предыдущего слоя целиком.
func FindNull(n *yaml.Node, path string) string {
	switch n.Kind {
	case yaml.DocumentNode:
		for _, c := range n.Content {
			if r := FindNull(c, path); r != "" {
				return r
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			p := strings.TrimPrefix(path+"."+n.Content[i].Value, ".")
			if IsNull(n.Content[i+1]) {
				return p
			}
			if r := FindNull(n.Content[i+1], p); r != "" {
				return r
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			p := fmt.Sprintf("%s[%d]", path, i)
			if IsNull(c) {
				return p
			}
			if r := FindNull(c, p); r != "" {
				return r
			}
		}
	}
	return ""
}
