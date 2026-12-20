package release

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/semver"
)

var dateRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

// CheckOptions — входные данные проверки выпуска.
type CheckOptions struct {
	// Version — выпускаемая версия vX.Y.Z.
	Version string
	// Today — дата выпуска YYYY-MM-DD (UTC).
	Today string
	// Changelog — содержимое CHANGELOG.md.
	Changelog []byte
	// Tags — существующие теги; строки не вида vX.Y.Z пропускаются.
	Tags []string
	// RepoURL — адрес репозитория для подсказок; пусто — заглушка.
	RepoURL string
}

// Check проверяет, что версию можно выпустить: формат, раздел и ссылки CHANGELOG, теги.
// Возвращает все найденные проблемы; ошибка — неверные входные данные.
// Тег, однажды попавший в proxy.golang.org, заменить нельзя, поэтому проверка идёт до его создания.
func Check(o CheckOptions) ([]string, error) {
	if !dateRe.MatchString(o.Today) {
		return nil, fmt.Errorf("дата выпуска должна быть YYYY-MM-DD, получено %q", o.Today)
	}
	if !semver.Valid(o.Version) {
		return []string{fmt.Sprintf("версия %q не вида vX.Y.Z (например v0.2.0; без предрелизов и ведущих нулей)", o.Version)}, nil
	}
	repo := strings.TrimRight(o.RepoURL, "/")
	if repo == "" {
		repo = "<адрес репозитория>"
	}
	x := strings.TrimPrefix(o.Version, "v")
	xre := regexp.QuoteMeta(x)
	vre := "v" + xre
	lines := strings.Split(strings.ReplaceAll(string(o.Changelog), "\r", ""), "\n")
	var problems []string

	// Раздел версии с датой выпуска.
	var header string
	for _, l := range lines {
		if l == "## ["+x+"]" || strings.HasPrefix(l, "## ["+x+"] ") || strings.HasPrefix(l, "## ["+x+"]\t") {
			header = l
			break
		}
	}
	want := "## [" + x + "] - " + o.Today
	switch {
	case header == "":
		problems = append(problems, fmt.Sprintf("в CHANGELOG нет раздела «%s» (дата выпуска — сегодня по UTC: %s)", want, o.Today))
	case strings.TrimRight(header, " \t") != want:
		problems = append(problems, fmt.Sprintf("заголовок раздела «%s», ожидался «%s»: дата выпуска — сегодня по UTC: %s, не по местному времени", header, want, o.Today))
	default:
		if body, _ := Notes(o.Changelog, o.Version); body == "" {
			problems = append(problems, fmt.Sprintf("раздел «%s» пуст: опишите изменения версии", want))
		}
	}

	// Ссылки внизу: формы GitHub (/releases/tag/, /compare/) и GitLab (/-/releases/, /-/tags/, /-/compare/).
	verLink := regexp.MustCompile(`(?m)^\[` + xre + `\]: \S+/(releases/tag/` + vre + `|-/releases/` + vre + `|-/tags/` + vre +
		`|(-/)?compare/v\S+\.\.\.` + vre + `)[ \t]*$`)
	if !verLink.MatchString(strings.Join(lines, "\n")) {
		problems = append(problems, fmt.Sprintf("нет ссылки на версию: «[%s]: %s/compare/<предыдущий тег>...%s» (для первой версии — «%s/releases/tag/%s»; на GitLab — /-/compare/ и /-/releases/)",
			x, repo, o.Version, repo, o.Version))
	}
	unrel := regexp.MustCompile(`(?m)^\[Unreleased\]: \S+/(-/)?compare/` + vre + `\.\.\.HEAD[ \t]*$`)
	if !unrel.MatchString(strings.Join(lines, "\n")) {
		problems = append(problems, fmt.Sprintf("ссылка [Unreleased] не обновлена: ожидалась «[Unreleased]: %s/compare/%s...HEAD»", repo, o.Version))
	}

	// Теги: только vX.Y.Z, пробелы и \r по краям отбрасываются.
	latestTag := ""
	for _, t := range o.Tags {
		t = strings.TrimSpace(t)
		if !semver.Valid(t) {
			continue
		}
		if t == o.Version {
			problems = append(problems, fmt.Sprintf("тег %s уже есть: версию нельзя выпустить повторно, выберите следующую", o.Version))
			latestTag = ""
			break
		}
		if latestTag == "" || semver.Less(latestTag, t) {
			latestTag = t
		}
	}
	if latestTag != "" && !semver.Less(latestTag, o.Version) {
		problems = append(problems, fmt.Sprintf("версия %s не больше последнего тега %s", o.Version, latestTag))
	}
	return problems, nil
}
