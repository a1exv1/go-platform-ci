// Package contract сверяет .ci-out/ задач фикстур в самопроверке обоих CI с одним эталоном
// tests/ci-out.golden (ADR 0005, решение 5): пути файлов, ключи *.env (без значений) и ключи
// platform-ci env. Сообщение о расхождении называет CI, задачу и лишний или недостающий путь/ключ.
//
// Формат эталона — строка на путь или ключ, «#» до конца строки — комментарий:
//
//	<фикстура> <задача> <путь>        — файл .ci-out/<путь> задачи;
//	<фикстура> <задача> <путь> KEY    — ключ KEY в .ci-out/<путь> (*.env);
//	<путь>?                           — необязательный файл (должен быть в таблице README);
//	only:<github|gitlab> …  # причина — строка только для одного CI, причина обязательна;
//	- env stdout KEY                  — ключ вывода platform-ci env.
//
// Раскладка артефактов:
//   - github: <DIR>/<артефакт>/…, где артефакт — library-<задача>, service-<задача> или
//     platform-upgrade (actions/download-artifact по шаблону, каждый в свой каталог);
//   - gitlab: <DIR>/<фикстура>/.ci-out/…: needs с artifacts распаковывает артефакты всех задач
//     фикстуры в один каталог, поэтому задачу по файлу не определить — сравнение идёт по
//     объединению задач фикстуры (ограничение GitLab, а не эталона).
package contract

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/a1exv1/go-platform-ci/internal/cli"
)

// EnvTask — «задача» ключей platform-ci env в эталоне; фикстура и путь у неё — EnvFixture, EnvPath.
const (
	EnvTask    = "env"
	EnvFixture = "-"
	EnvPath    = "stdout"
)

// CIs — допустимые значения ci.
var CIs = []string{"github", "gitlab"}

// Entry — строка эталона.
type Entry struct {
	Only     string // "", "github" или "gitlab"
	Reason   string // причина для only:
	Fixture  string
	Task     string
	Path     string // относительно .ci-out/, через «/»
	Key      string // пусто — строка о файле
	Optional bool
	Line     int
}

var (
	keyRe  = regexp.MustCompile(`^PLATFORM_CI_[A-Z0-9_]+$`)
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// Parse читает эталон.
func Parse(r io.Reader) ([]Entry, error) {
	var out []Entry
	seen := map[string]int{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line, comment, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		e := Entry{Line: n}
		if ci, ok := strings.CutPrefix(f[0], "only:"); ok {
			if !validCI(ci) {
				return nil, fmt.Errorf("строка %d: only:%s — ожидалось only:github или only:gitlab", n, ci)
			}
			e.Only, e.Reason = ci, strings.TrimSpace(comment)
			if e.Reason == "" {
				return nil, fmt.Errorf("строка %d: у only:%s нет причины (# причина)", n, ci)
			}
			f = f[1:]
		}
		if len(f) != 3 && len(f) != 4 {
			return nil, fmt.Errorf("строка %d: ожидалось «<фикстура> <задача> <путь> [KEY]», получено %q", n, line)
		}
		e.Fixture, e.Task, e.Path = f[0], f[1], f[2]
		if p, ok := strings.CutSuffix(e.Path, "?"); ok {
			e.Path, e.Optional = p, true
		}
		if len(f) == 4 {
			e.Key = f[3]
			if !keyRe.MatchString(e.Key) {
				return nil, fmt.Errorf("строка %d: ключ %q не PLATFORM_CI_[A-Z0-9_]+", n, e.Key)
			}
			if e.Optional {
				return nil, fmt.Errorf("строка %d: «?» — только у строки файла, не у ключа", n)
			}
		}
		if e.Task == EnvTask {
			if e.Fixture != EnvFixture || e.Path != EnvPath || e.Key == "" || e.Optional {
				return nil, fmt.Errorf("строка %d: ключи platform-ci env — «%s %s %s KEY»", n, EnvFixture, EnvTask, EnvPath)
			}
		} else {
			if !nameRe.MatchString(e.Fixture) || !nameRe.MatchString(e.Task) {
				return nil, fmt.Errorf("строка %d: фикстура и задача — строчные латинские буквы, цифры и дефис", n)
			}
			if e.Path == "" || strings.HasPrefix(e.Path, "/") || strings.Contains(e.Path, "..") || strings.HasPrefix(e.Path, ".ci-out") {
				return nil, fmt.Errorf("строка %d: путь %q — относительно .ci-out/", n, e.Path)
			}
			if e.Key != "" && !strings.HasSuffix(e.Path, ".env") {
				return nil, fmt.Errorf("строка %d: ключ — только у *.env", n)
			}
		}
		id := strings.Join([]string{e.Only, e.Fixture, e.Task, e.Path, e.Key}, " ")
		if prev, dup := seen[id]; dup {
			return nil, fmt.Errorf("строка %d: повтор строки %d", n, prev)
		}
		seen[id] = n
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("эталон: %w", err)
	}
	// Строка ключа требует строки файла с теми же only, фикстурой, задачей и путём: иначе ключ
	// проверялся бы у файла, которого эталон не ждёт (или ждёт в другой задаче).
	for _, e := range out {
		if e.Key == "" || e.Task == EnvTask {
			continue
		}
		if _, ok := seen[strings.Join([]string{e.Only, e.Fixture, e.Task, e.Path, ""}, " ")]; !ok {
			return nil, fmt.Errorf("строка %d: у ключа %s нет строки файла «%s%s %s %s»", e.Line, e.Key, onlyPrefix(e.Only), e.Fixture, e.Task, e.Path)
		}
	}
	return out, nil
}

func onlyPrefix(ci string) string {
	if ci == "" {
		return ""
	}
	return "only:" + ci + " "
}

// ParseFile читает эталон из файла.
func ParseFile(path string) ([]Entry, error) {
	b, err := os.ReadFile(path) //nolint:gosec // путь эталона задаёт тест
	if err != nil {
		return nil, fmt.Errorf("эталон: %w", err)
	}
	g, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return g, nil
}

func validCI(ci string) bool { return ci == "github" || ci == "gitlab" }

// artifactFixtures — префикс имени артефакта GitHub (вход artifact-prefix в ci.yml) → фикстура.
var artifactFixtures = map[string]string{"library-": "go-library", "service-": "go-service"}

// githubArtifact — фикстура и задача эталона по имени артефакта GitHub. Задача эталона — имя
// артефакта без префикса, кроме: test-go<версия> (матрица) → test; image-publish → image (публикация
// и сборка без неё пишут одно и то же, на GitLab — задачи image-publish и ko-image);
// platform-upgrade (platform-upgrade.yml без artifact-prefix, вызван на tests/go-service).
func githubArtifact(name string) (fixture, task string, ok bool) {
	if name == "platform-upgrade" {
		return "go-service", "platform-upgrade", true
	}
	for prefix, fx := range artifactFixtures {
		rest, found := strings.CutPrefix(name, prefix)
		if !found || rest == "" {
			continue
		}
		switch {
		case strings.HasPrefix(rest, "test-go"):
			rest = "test"
		case rest == "image-publish":
			rest = "image"
		}
		return fx, rest, true
	}
	return "", "", false
}

// Compare сравнивает артефакты в dir с эталоном для ci («github» или «gitlab») и ключи
// platform-ci env текущего окружения. Пустой результат — совпадение.
func Compare(golden []Entry, ci, dir string) []string {
	var buf, errb bytes.Buffer
	if code := cli.Run(context.Background(), []string{"env"}, &buf, &errb, os.Getenv); code != 0 {
		return []string{fmt.Sprintf("%s: задача %s: platform-ci env: код %d: %s", ci, EnvTask, code, strings.TrimSpace(errb.String()))}
	}
	return compare(golden, ci, dir, strings.Split(strings.TrimRight(buf.String(), "\n"), "\n"))
}

// compare — Compare с готовым выводом platform-ci env (строки KEY=value).
func compare(golden []Entry, ci, dir string, envLines []string) []string {
	if !validCI(ci) {
		return []string{fmt.Sprintf("ci %q: ожидалось github или gitlab", ci)}
	}
	var want []Entry
	for _, e := range golden {
		if e.Only == "" || e.Only == ci {
			want = append(want, e)
		}
	}
	var msgs []string
	msgs = append(msgs, compareEnv(want, ci, envLines)...)
	if ci == "github" {
		msgs = append(msgs, compareGitHub(want, dir)...)
	} else {
		msgs = append(msgs, compareGitLab(want, dir)...)
	}
	return msgs
}

// compareEnv — ключи platform-ci env и PLATFORM_CI_HOST, равный ci (окружение распознано).
func compareEnv(want []Entry, ci string, lines []string) []string {
	var exp []Entry
	for _, e := range want {
		if e.Task == EnvTask {
			exp = append(exp, e)
		}
	}
	got := map[string]bool{}
	host := ""
	for _, l := range lines {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		got[k] = true
		if k == "PLATFORM_CI_HOST" {
			host = v
		}
	}
	scope := fmt.Sprintf("%s: задача %s", ci, EnvTask)
	msgs := compareKeys(scope, "вывод platform-ci env", exp, got)
	if host != ci {
		msgs = append(msgs, fmt.Sprintf("%s: PLATFORM_CI_HOST=%s, ожидалось %s", scope, host, ci))
	}
	return msgs
}

// group — ожидания одного сравнения: файлы и ключи по путям.
type group struct {
	files []Entry
	keys  map[string][]Entry
}

func newGroup() *group { return &group{keys: map[string][]Entry{}} }

func (g *group) add(e Entry) {
	if e.Key == "" {
		g.files = append(g.files, e)
	} else {
		g.keys[e.Path] = append(g.keys[e.Path], e)
	}
}

// check сравнивает файлы каталога .ci-out (root) с ожиданиями группы.
func (g *group) check(scope, root string) []string {
	have, err := listFiles(root)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", scope, err)}
	}
	var msgs []string
	known := map[string]bool{}
	for _, e := range g.files {
		known[e.Path] = true
		if !have[e.Path] && !e.Optional {
			msgs = append(msgs, fmt.Sprintf("%s: нет .ci-out/%s", scope, e.Path))
		}
	}
	for _, p := range sortedKeys(have) {
		if !known[p] {
			msgs = append(msgs, fmt.Sprintf("%s: лишний .ci-out/%s", scope, p))
		}
	}
	for _, p := range sortedKeys(g.keys) {
		if !have[p] {
			continue // отсутствие файла уже названо выше
		}
		got, err := envKeys(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			msgs = append(msgs, fmt.Sprintf("%s: .ci-out/%s: %v", scope, p, err))
			continue
		}
		msgs = append(msgs, compareKeys(scope, ".ci-out/"+p, g.keys[p], got)...)
	}
	return msgs
}

// compareKeys — недостающие и лишние ключи.
func compareKeys(scope, where string, exp []Entry, got map[string]bool) []string {
	var msgs []string
	known := map[string]bool{}
	for _, e := range exp {
		known[e.Key] = true
		if !got[e.Key] {
			msgs = append(msgs, fmt.Sprintf("%s: в %s нет ключа %s", scope, where, e.Key))
		}
	}
	for _, k := range sortedKeys(got) {
		if !known[k] {
			msgs = append(msgs, fmt.Sprintf("%s: в %s лишний ключ %s", scope, where, k))
		}
	}
	return msgs
}

// compareGitHub — по задачам: каждый артефакт сравнивается с эталоном своей задачи; у каждой задачи
// эталона должен быть хотя бы один артефакт (у матрицы test — по артефакту на версию Go).
func compareGitHub(want []Entry, dir string) []string {
	groups := map[[2]string]*group{}
	for _, e := range want {
		if e.Task == EnvTask {
			continue
		}
		k := [2]string{e.Fixture, e.Task}
		if groups[k] == nil {
			groups[k] = newGroup()
		}
		groups[k].add(e)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return []string{fmt.Sprintf("github: каталог артефактов: %v", err)}
	}
	var msgs []string
	seen := map[[2]string]bool{}
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		fx, task, ok := githubArtifact(d.Name())
		if !ok {
			msgs = append(msgs, fmt.Sprintf("github: артефакт %s: имя не сопоставлено с фикстурой и задачей (internal/contract)", d.Name()))
			continue
		}
		k := [2]string{fx, task}
		seen[k] = true
		g := groups[k]
		if g == nil {
			g = newGroup() // задача без файлов в эталоне: любой файл — лишний
		}
		scope := fmt.Sprintf("github: фикстура %s, задача %s (артефакт %s)", fx, task, d.Name())
		msgs = append(msgs, g.check(scope, filepath.Join(dir, d.Name()))...)
	}
	for _, k := range sortedGroupKeys(groups) {
		if !seen[k] && hasRequired(groups[k]) {
			msgs = append(msgs, fmt.Sprintf("github: фикстура %s, задача %s: нет артефакта", k[0], k[1]))
		}
	}
	return msgs
}

// compareGitLab — по фикстурам: needs с artifacts распаковывает .ci-out/ всех задач фикстуры
// в <DIR>/<фикстура>/.ci-out/, поэтому ожидание — объединение задач фикстуры.
func compareGitLab(want []Entry, dir string) []string {
	groups := map[string]*group{}
	for _, e := range want {
		if e.Task == EnvTask {
			continue
		}
		if groups[e.Fixture] == nil {
			groups[e.Fixture] = newGroup()
		}
		groups[e.Fixture].add(e)
	}
	var msgs []string
	for _, fx := range sortedKeys(groups) {
		scope := fmt.Sprintf("gitlab: фикстура %s", fx)
		msgs = append(msgs, groups[fx].check(scope, filepath.Join(dir, fx, ".ci-out"))...)
	}
	return msgs
}

func hasRequired(g *group) bool {
	for _, e := range g.files {
		if !e.Optional {
			return true
		}
	}
	return false
}

// listFiles — файлы под root (пути через «/»); нет каталога — пустое множество.
func listFiles(root string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root && os.IsNotExist(err) {
				return filepath.SkipDir
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return fmt.Errorf("путь %s: %w", p, err)
		}
		out[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("каталог %s: %w", root, err)
	}
	return out, nil
}

// envKeys — ключи файла KEY=value (значения не читаются в сообщения).
func envKeys(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // файл артефакта из каталога, заданного задачей contract
	if err != nil {
		return nil, fmt.Errorf("чтение: %w", err)
	}
	out := map[string]bool{}
	for l := range strings.SplitSeq(strings.TrimRight(string(b), "\n"), "\n") {
		if k, _, ok := strings.Cut(l, "="); ok {
			out[k] = true
		}
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedGroupKeys(m map[[2]string]*group) [][2]string {
	out := make([][2]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}
