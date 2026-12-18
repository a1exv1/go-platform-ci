// Package versioncheck сверяет версию вызванного адаптера go-platform-ci с ?ref= в include
// общих Taskfile (taskfiles/go.yml, taskfiles/service.yml) потребителя. Хост не важен:
// репозиторий ci может быть подключён с GitHub или с зеркала.
package versioncheck

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Include — разобранный адрес include общего Taskfile.
type Include struct {
	// Local — локальный путь (без схемы): так подключают фикстуры самого ci.
	Local bool
	// Host — хост без порта, в нижнем регистре.
	Host string
	// Repo — путь репозитория без .git, в нижнем регистре.
	Repo string
	// Ref — значение параметра ref.
	Ref string
}

// Key — host/repo: по нему сравниваются include и адреса репозитория ci.
func (i Include) Key() string { return i.Host + "/" + i.Repo }

// HTTPSURL — адрес для git ls-remote (по https и для ssh-форм).
func (i Include) HTTPSURL() string { return "https://" + i.Host + "/" + i.Repo + ".git" }

// ParseInclude разбирает адрес include вида <источник>//<путь>?ref=<ref>, где источник —
// https://<хост>/<путь>.git, ssh://git@<хост>[:порт]/<путь>.git, git@<хост>:<путь>.git
// или git@<хост>/<путь>.git. Путь без схемы — локальный include.
func ParseInclude(s string) (Include, error) {
	var rest string
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		rest = s[strings.Index(s, "://")+3:]
	case strings.HasPrefix(s, "ssh://"):
		rest = strings.TrimPrefix(s, "ssh://")
		if i := strings.Index(rest, "@"); i >= 0 && i < strings.Index(rest, "/") {
			rest = rest[i+1:]
		}
	case strings.HasPrefix(s, "git@"):
		rest = strings.TrimPrefix(s, "git@")
		if i := strings.IndexAny(rest, ":/"); i >= 0 {
			rest = rest[:i] + "/" + rest[i+1:]
		}
	case strings.Contains(s, "://"):
		return Include{}, fmt.Errorf("неподдерживаемая схема адреса include (%s)", s)
	default:
		return Include{Local: true}, nil
	}
	rest, query, _ := strings.Cut(rest, "?")
	src, _, ok := strings.Cut(rest, "//")
	if !ok {
		return Include{}, fmt.Errorf("неподдерживаемый адрес include (%s): ожидается <репозиторий>.git//taskfiles/<файл>.yml?ref=<версия>", s)
	}
	host, repo, ok := strings.Cut(src, "/")
	if !ok || repo == "" {
		return Include{}, fmt.Errorf("в адресе include нет пути репозитория (%s)", s)
	}
	if h, port, found := strings.Cut(host, ":"); found && isDigits(port) {
		host = h
	}
	inc := Include{Host: strings.ToLower(host), Repo: strings.ToLower(strings.TrimSuffix(repo, ".git"))}
	for _, kv := range strings.Split(query, "&") {
		if v, found := strings.CutPrefix(kv, "ref="); found {
			inc.Ref = v
		}
	}
	return inc, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// repoKey приводит адрес репозитория (https://host/path[.git]) к виду host/path.
func repoKey(url string) string {
	u := strings.ToLower(strings.TrimRight(url, "/"))
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.Index(u, "@"); i >= 0 && i < strings.Index(u, "/") {
		u = u[i+1:]
	}
	host, path, _ := strings.Cut(u, "/")
	if h, port, found := strings.Cut(host, ":"); found && isDigits(port) {
		host = h
	}
	return host + "/" + strings.TrimSuffix(path, ".git")
}

// findIncludes — адреса include taskfiles/go.yml и taskfiles/service.yml из ключа includes Taskfile:
// строковое значение или поле taskfile; блочная и flow-форма, кавычки и комментарии разбирает YAML.
func findIncludes(taskfile []byte) ([]string, error) {
	var tf struct {
		Includes map[string]yaml.Node `yaml:"includes"`
	}
	if err := yaml.Unmarshal(taskfile, &tf); err != nil {
		return nil, fmt.Errorf("содержимое Taskfile не разбирается как YAML: %w", err)
	}
	var out []string
	for _, n := range tf.Includes {
		var v string
		switch n.Kind {
		case yaml.ScalarNode:
			v = n.Value
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == "taskfile" {
					v = n.Content[i+1].Value
				}
			}
		}
		path, _, _ := strings.Cut(v, "?")
		if strings.HasSuffix(path, "taskfiles/go.yml") || strings.HasSuffix(path, "taskfiles/service.yml") {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out, nil
}
