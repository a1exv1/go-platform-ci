// Package gomod читает путь модуля из go.mod без внешних зависимостей.
package gomod

import (
	"errors"
	"strconv"
	"strings"
)

// ModulePath возвращает путь из директивы module файла go.mod.
func ModulePath(gomod []byte) (string, error) {
	for line := range strings.SplitSeq(string(gomod), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		rest, ok := strings.CutPrefix(line, "module")
		if !ok || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		p := strings.TrimSpace(rest)
		if uq, err := strconv.Unquote(p); err == nil {
			p = uq
		}
		if p != "" {
			return p, nil
		}
	}
	return "", errors.New("в go.mod нет директивы module")
}
