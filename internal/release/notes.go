// Package release — правила выпуска версии: CHANGELOG (Keep a Changelog), теги, доступность модуля через прокси.
package release

import (
	"errors"
	"strings"
)

// ErrNoSection — в CHANGELOG нет раздела версии.
var ErrNoSection = errors.New("в CHANGELOG нет раздела версии")

// Notes возвращает тело раздела «## [X.Y.Z]…» (version — vX.Y.Z или X.Y.Z): строки после заголовка
// до следующего заголовка «## » или до первой строки-ссылки «[…]: …», без пустых строк по краям и без \r.
func Notes(changelog []byte, version string) (string, error) {
	h := "## [" + strings.TrimPrefix(version, "v") + "]"
	var body []string
	found := false
	for _, line := range strings.Split(string(changelog), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if found {
			if strings.HasPrefix(line, "## ") || isLinkDef(line) {
				break
			}
			body = append(body, line)
			continue
		}
		if line == h || strings.HasPrefix(line, h+" ") {
			found = true
		}
	}
	if !found {
		return "", ErrNoSection
	}
	for len(body) > 0 && strings.TrimSpace(body[0]) == "" {
		body = body[1:]
	}
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body = body[:len(body)-1]
	}
	return strings.Join(body, "\n"), nil
}

// isLinkDef — строка-определение ссылки Markdown: «[x]: …».
func isLinkDef(line string) bool {
	if !strings.HasPrefix(line, "[") {
		return false
	}
	i := strings.Index(line, "]: ")
	return i > 1 && !strings.Contains(line[1:i], "]")
}
