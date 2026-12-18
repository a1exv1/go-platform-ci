// Package lintconfig собирает .golangci.yml из встроенного эталона (два слоя) и .golangci.local.yml.
package lintconfig

import (
	"errors"

	"go.yaml.in/yaml/v4"
)

// root возвращает корневой словарь документа; nil — документ пуст.
func root(n *yaml.Node) (*yaml.Node, error) {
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

// Merge дописывает src в dst с семантикой yq «. *+»: словари сливаются вглубь,
// списки дописываются, остальное (скаляры, смена типа) перекрывается значением из src.
func Merge(dst, src *yaml.Node) error {
	s, err := root(src)
	if err != nil || s == nil {
		return err
	}
	d, err := root(dst)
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
		j := index(d, k.Value)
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

// index — позиция ключа в словаре или -1.
func index(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// get спускается по ключам словарей; nil — пути нет.
func get(n *yaml.Node, path ...string) *yaml.Node {
	for _, k := range path {
		if n == nil || n.Kind != yaml.MappingNode {
			return nil
		}
		i := index(n, k)
		if i < 0 {
			return nil
		}
		n = n.Content[i+1]
	}
	return n
}

// remove удаляет ключ из словаря.
func remove(m *yaml.Node, key string) {
	if i := index(m, key); i >= 0 {
		m.Content = append(m.Content[:i], m.Content[i+2:]...)
	}
}
