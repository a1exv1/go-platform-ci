// Package upgrade сравнивает версию шаблона из .platform.yaml сервиса с последней версией шаблона.
package upgrade

import (
	"errors"
	"fmt"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/semver"
)

// Result — итог сравнения.
type Result struct {
	Current, Latest string
	Upgrade         bool
}

// String — «current=… latest=… upgrade=…» или «current=…», если последняя версия не задана.
func (r Result) String() string {
	if r.Latest == "" {
		return "current=" + r.Current
	}
	return fmt.Sprintf("current=%s latest=%s upgrade=%t", r.Current, r.Latest, r.Upgrade)
}

// Compare читает верхнеуровневую строку «template: vX.Y.Z» (кавычки и комментарий допустимы; YAML-парсер
// не нужен) и сравнивает с latest. Пустой latest — только проверка файла. Upgrade — latest строго больше.
func Compare(platformYAML []byte, latest string) (Result, error) {
	current := ""
	found := false
	for _, line := range strings.Split(string(platformYAML), "\n") {
		line = strings.TrimSuffix(line, "\r")
		rest, ok := strings.CutPrefix(line, "template:")
		if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		v := strings.TrimSpace(rest)
		if i := strings.IndexFunc(v, func(r rune) bool { return r == '#' }); i > 0 && (v[i-1] == ' ' || v[i-1] == '\t') {
			v = strings.TrimSpace(v[:i])
		}
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		current, found = v, true
		break
	}
	if !found {
		return Result{}, errors.New("нет верхнеуровневого поля template")
	}
	for _, v := range []string{current, latest} {
		if v == latest && latest == "" {
			continue
		}
		if !semver.Valid(v) {
			return Result{}, fmt.Errorf("версия %q не вида vX.Y.Z (например v0.2.0)", v)
		}
	}
	r := Result{Current: current, Latest: latest}
	if latest != "" {
		r.Upgrade = semver.Less(current, latest)
	}
	return r, nil
}
