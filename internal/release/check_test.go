package release

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
)

const today = "2026-12-18"

func load(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// edit применяет к тексту замены по регулярным выражениям (аналог sed в тестах v0.1).
func edit(s string, pairs ...string) string {
	for i := 0; i < len(pairs); i += 2 {
		s = regexp.MustCompile(pairs[i]).ReplaceAllString(s, pairs[i+1])
	}
	return s
}

func TestCheck(t *testing.T) {
	valid := load(t, "changelog-release.md")
	first := load(t, "changelog-first.md")
	const gl = "https://gitlab.com/g/p"
	tests := []struct {
		name      string
		version   string
		changelog string
		tags      []string
		ok        bool
		want      []string // фрагменты, которые должны быть среди проблем
	}{
		{name: "корректный CHANGELOG", version: "v0.2.0", changelog: valid, tags: []string{"v0.1.0"}, ok: true},
		{name: "первый выпуск, тегов нет", version: "v0.1.0", changelog: first, ok: true},
		{
			name: "строки не вида vX.Y.Z в списке тегов пропускаются", version: "v0.2.0", changelog: valid,
			tags: []string{"", "latest", "v0.1.0-rc.1", "  v0.1.0  ", "v0.1.0\r", "v9.0.0 # не тег", "v1", "release-v9.9.9"}, ok: true,
		},
		{
			name: "нет раздела", version: "v0.2.0", changelog: edit(valid, `(?m)^## \[0\.2\.0\].*\n`, ""), tags: []string{"v0.1.0"},
			want: []string{"## [0.2.0] - " + today, "сегодня по UTC: " + today},
		},
		{
			name: "дата не сегодняшняя", version: "v0.2.0", changelog: edit(valid, `(?m)^## \[0\.2\.0\] - 2026-12-18$`, "## [0.2.0] - 2026-12-17"),
			tags: []string{"v0.1.0"}, want: []string{"2026-12-17", today, "сегодня по UTC: " + today, "не по местному времени"},
		},
		{
			name: "раздел без даты", version: "v0.2.0", changelog: edit(valid, `(?m)^## \[0\.2\.0\] - 2026-12-18$`, "## [0.2.0]"),
			tags: []string{"v0.1.0"}, want: []string{today},
		},
		{
			name: "пустой раздел", version: "v0.2.0", changelog: edit(valid, `(?s)(## \[0\.2\.0\] - 2026-12-18\n).*?(## \[0\.1\.0\])`, "$1\n$2"),
			tags: []string{"v0.1.0"}, want: []string{"пуст"},
		},
		{
			name: "нет ссылки на версию", version: "v0.2.0", changelog: edit(valid, `(?m)^\[0\.2\.0\]:.*\n`, ""), tags: []string{"v0.1.0"},
			want: []string{"[0.2.0]:"},
		},
		{
			name: "ссылка на версию releases/tag", version: "v0.2.0",
			changelog: edit(valid, `(?m)^\[0\.2\.0\]: .*`, "[0.2.0]: https://github.com/a1exv1/go-platform-ci/releases/tag/v0.2.0"),
			tags:      []string{"v0.1.0"}, ok: true,
		},
		{
			name: "ссылка на версию ведёт на другую версию", version: "v0.2.0",
			changelog: edit(valid, `(?m)^\[0\.2\.0\]: .*`, "[0.2.0]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...v0.1.1"),
			tags:      []string{"v0.1.0"}, want: []string{"[0.2.0]:"},
		},
		{
			name: "[Unreleased] не обновлён", version: "v0.2.0",
			changelog: edit(valid, `(?m)^\[Unreleased\]: .*`, "[Unreleased]: https://github.com/a1exv1/go-platform-ci/compare/v0.1.0...HEAD"),
			tags:      []string{"v0.1.0"}, want: []string{"[Unreleased]:", "v0.2.0...HEAD"},
		},
		{
			name: "нет ссылки [Unreleased]", version: "v0.2.0", changelog: edit(valid, `(?m)^\[Unreleased\]:.*\n`, ""),
			tags: []string{"v0.1.0"}, want: []string{"[Unreleased]:"},
		},
		{name: "тег уже есть", version: "v0.2.0", changelog: valid, tags: []string{"v0.1.0", "v0.2.0"}, want: []string{"v0.2.0 уже есть"}},
		{name: "версия меньше существующей", version: "v0.2.0", changelog: valid, tags: []string{"v0.1.0", "v0.3.0"}, want: []string{"v0.3.0"}},
		{name: "v0.1.0 при существующем v0.2.0", version: "v0.1.0", changelog: first, tags: []string{"v0.2.0"}, want: []string{"v0.2.0"}},
		{name: "v0.10.0 после v0.9.0", version: "v0.10.0", changelog: edit(first, `0\.1\.0`, "0.10.0"), tags: []string{"v0.9.0", "v0.2.0"}, ok: true},
		{
			name: "v0.9.0 при существующем v0.10.0", version: "v0.9.0", changelog: edit(first, `0\.1\.0`, "0.9.0"), tags: []string{"v0.10.0"},
			want: []string{"v0.10.0"},
		},
		{name: "мажорная версия больше", version: "v1.0.0", changelog: edit(first, `0\.1\.0`, "1.0.0"), tags: []string{"v0.99.99"}, ok: true},
		{name: "0.2.0 без v", version: "0.2.0", changelog: valid, tags: []string{"v0.1.0"}, want: []string{"vX.Y.Z"}},
		{name: "предрелиз v0.2.0-rc.1", version: "v0.2.0-rc.1", changelog: valid, tags: []string{"v0.1.0"}, want: []string{"vX.Y.Z"}},
		{name: "ведущий ноль v0.02.0", version: "v0.02.0", changelog: valid, tags: []string{"v0.1.0"}, want: []string{"vX.Y.Z"}},
		{name: "пустая версия", version: "", changelog: valid, tags: []string{"v0.1.0"}, want: []string{"vX.Y.Z"}},
		{
			name: "несколько ошибок сразу", version: "v0.2.0",
			changelog: edit(valid, `(?m)^## \[0\.2\.0\] - 2026-12-18$`, "## [0.2.0] - 2026-12-01", `(?m)^\[0\.2\.0\]:.*\n`, "", `compare/v0\.2\.0\.\.\.HEAD`, "compare/v0.1.0...HEAD"),
			tags:      []string{"v0.1.0", "v0.2.0"}, want: []string{"2026-12-01", "[0.2.0]:", "[Unreleased]:", "v0.2.0 уже есть"},
		},
		{name: "CHANGELOG с CRLF", version: "v0.2.0", changelog: strings.ReplaceAll(valid, "\n", "\r\n"), tags: []string{"v0.1.0"}, ok: true},
		// GitLab: формы ссылок /-/compare/, /-/releases/, /-/tags/.
		{
			name: "gitlab: compare", version: "v0.2.0",
			changelog: edit(valid, `https://github\.com/a1exv1/go-platform-ci/compare/`, gl+"/-/compare/"), tags: []string{"v0.1.0"}, ok: true,
		},
		{
			name: "gitlab: первый выпуск /-/releases/", version: "v0.1.0",
			changelog: edit(first, `https://github\.com/a1exv1/go-platform-ci/releases/tag/`, gl+"/-/releases/", `https://github\.com/a1exv1/go-platform-ci/compare/`, gl+"/-/compare/"),
			ok:        true,
		},
		{
			name: "gitlab: первый выпуск /-/tags/", version: "v0.1.0",
			changelog: edit(first, `https://github\.com/a1exv1/go-platform-ci/releases/tag/`, gl+"/-/tags/", `https://github\.com/a1exv1/go-platform-ci/compare/`, gl+"/-/compare/"),
			ok:        true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems, err := Check(CheckOptions{Version: tt.version, Today: today, Changelog: []byte(tt.changelog), Tags: tt.tags, RepoURL: gl})
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if tt.ok != (len(problems) == 0) {
				t.Fatalf("проблемы: %q", problems)
			}
			all := strings.Join(problems, "\n")
			for _, w := range tt.want {
				if !strings.Contains(all, w) {
					t.Errorf("нет %q в %q", w, all)
				}
			}
		})
	}
}

func TestCheckHintsUseRepoURL(t *testing.T) {
	cl := edit(load(t, "changelog-release.md"), `(?m)^\[(0\.2\.0|Unreleased)\]:.*\n`, "")
	problems, _ := Check(CheckOptions{Version: "v0.2.0", Today: today, Changelog: []byte(cl), Tags: []string{"v0.1.0"}, RepoURL: "https://gitlab.com/g/p"})
	all := strings.Join(problems, "\n")
	if !strings.Contains(all, "https://gitlab.com/g/p/") || strings.Contains(all, "github.com") {
		t.Fatalf("подсказки не по адресу репозитория: %q", all)
	}
}

func TestCheckBadDate(t *testing.T) {
	if _, err := Check(CheckOptions{Version: "v0.2.0", Today: "18.12.2026", Changelog: []byte(load(t, "changelog-release.md"))}); err == nil {
		t.Fatal("дата не YYYY-MM-DD: ожидалась ошибка")
	}
}

func TestNotes(t *testing.T) {
	valid := load(t, "changelog-release.md")
	first := load(t, "changelog-first.md")
	n020 := load(t, "notes-0.2.0.md")
	n010 := load(t, "notes-0.1.0.md")
	both := strings.Replace(valid, "## [0.2.0]", "## [0.10.0] - 2026-12-18\n\n- Десятая версия.\n\n## [0.2.0]", 1)
	tests := []struct{ name, version, changelog, want string }{
		{"раздел между заголовками", "v0.2.0", valid, n020},
		{"последний раздел перед ссылками", "v0.1.0", valid, n010},
		{"раздел первого выпуска", "v0.1.0", first, n010},
		{"CHANGELOG с CRLF", "v0.2.0", strings.ReplaceAll(valid, "\n", "\r\n"), n020},
		{"[0.1.0] при наличии [0.10.0]", "v0.1.0", both, n010},
		{"последний раздел в конце файла без ссылок", "v0.1.0", edit(valid, `(?m)^\[[^]]*\]: .*\n`, ""), n010},
		{"версия без v", "0.2.0", valid, n020},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Notes([]byte(tt.changelog), tt.version)
			if err != nil {
				t.Fatal(err)
			}
			if got != strings.TrimRight(tt.want, "\n") {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
	if _, err := Notes([]byte(valid), "v0.3.0"); !errors.Is(err, ErrNoSection) {
		t.Fatalf("нет раздела: err = %v", err)
	}
}
