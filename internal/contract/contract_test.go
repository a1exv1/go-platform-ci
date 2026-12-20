package contract

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	goldenPath = "../../tests/ci-out.golden"
	readmePath = "../../README.md"
)

// Флаги TestRuntime (задача contract обоих CI): task test-contract CI=<github|gitlab> DIR=<каталог>.
var (
	ciFlag  = flag.String("ci", "", "github или gitlab (TestRuntime)")
	dirFlag = flag.String("dir", "", "каталог артефактов; относительный — от корня репозитория (TestRuntime)")
)

// TestRuntime — сверка артефактов самопроверки с эталоном; без -args -ci … -dir … пропускается.
func TestRuntime(t *testing.T) {
	if *ciFlag == "" && *dirFlag == "" {
		t.Skip("нужны -args -ci=<github|gitlab> -dir=<каталог артефактов> (task test-contract)")
	}
	if *ciFlag == "" || *dirFlag == "" {
		t.Fatal("нужны оба флага: -ci и -dir")
	}
	dir := *dirFlag
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("../..", dir)
	}
	golden, err := ParseFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range Compare(golden, *ciFlag, dir) {
		t.Error(m)
	}
}

// README: таблицы раздела «Контракт .ci-out/» и ключи platform-ci env раздела «CLI platform-ci».
type readmeContract struct {
	files   map[string][]string        // файл → задачи Taskfile (строк файла в таблице может быть несколько)
	keys    map[string]map[string]bool // файл *.env → ключи
	envKeys map[string]bool            // ключи platform-ci env
}

var codeRe = regexp.MustCompile("`([^`]+)`")

// section — текст раздела «## <title>» до следующего «## ».
func section(t *testing.T, readme, title string) string {
	t.Helper()
	_, rest, ok := strings.Cut(readme, "\n## "+title+"\n")
	if !ok {
		t.Fatalf("README: нет раздела %q", title)
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

// tableRows — строки таблиц Markdown (без заголовка и разделителя): ячейки с кодом в `…`.
func tableRows(body string) [][][]string {
	var rows [][][]string
	for l := range strings.SplitSeq(body, "\n") {
		if !strings.HasPrefix(l, "|") || strings.HasPrefix(l, "|---") {
			continue
		}
		cells := strings.Split(strings.Trim(l, "|"), "|")
		row := make([][]string, len(cells))
		for i, c := range cells {
			for _, m := range codeRe.FindAllStringSubmatch(c, -1) {
				row[i] = append(row[i], m[1])
			}
		}
		if len(row[0]) == 0 {
			continue // строка заголовка
		}
		rows = append(rows, row)
	}
	return rows
}

func parseReadme(t *testing.T) readmeContract {
	t.Helper()
	b, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	readme := string(b)
	rc := readmeContract{files: map[string][]string{}, keys: map[string]map[string]bool{}, envKeys: map[string]bool{}}
	for _, row := range tableRows(section(t, readme, "Контракт `.ci-out/`")) {
		if len(row) < 2 || len(row[1]) == 0 {
			continue
		}
		file := row[0][0]
		if strings.HasPrefix(row[1][0], "PLATFORM_CI_") {
			if rc.keys[file] == nil {
				rc.keys[file] = map[string]bool{}
			}
			for _, k := range row[1] {
				rc.keys[file][k] = true
			}
			continue
		}
		rc.files[file] = append(rc.files[file], row[1][0])
	}
	for _, row := range tableRows(section(t, readme, "CLI `platform-ci`")) {
		if strings.HasPrefix(row[0][0], "PLATFORM_CI_") {
			rc.envKeys[row[0][0]] = true
		}
	}
	if len(rc.files) == 0 || len(rc.keys) == 0 || len(rc.envKeys) == 0 {
		t.Fatalf("README: таблицы контракта не разобраны: файлов %d, *.env %d, ключей env %d", len(rc.files), len(rc.keys), len(rc.envKeys))
	}
	return rc
}

// notFixtureTasks — задачи таблицы контракта, которых нет в самопроверке фикстур, с причиной.
var notFixtureTasks = map[string]string{
	"release-publish": "выпуск — не задача фикстур (release.yml проверяется выпуском самого ci)",
}

// goldenTaskTasks — задача эталона (задача CI, имя артефакта) → задачи Taskfile из столбца «Задача»
// таблицы README, которые она выполняет. В таблице нет столбца фикстуры, поэтому сверка — по паре
// (задача, файл), а не по фикстуре.
var goldenTaskTasks = map[string][]string{
	"lint":             {"repo-visibility", "lint"},
	"test":             {"test"},
	"test-integration": {"has-integration", "test-integration"},
	"proto":            {"proto-breaking"},
	"image":            {"image"},
	"platform-upgrade": {"platform-upgrade"},
}

// TestGoldenMatchesREADME — эталон не третья копия контракта: всё из эталона есть в таблице
// README у той же задачи, а каждая пара (задача, файл) таблицы для задач фикстур и каждый ключ —
// в эталоне.
func TestGoldenMatchesREADME(t *testing.T) {
	golden, err := ParseFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	rc := parseReadme(t)
	inGolden := map[string]bool{}
	goldenKeys := map[string]bool{}
	for _, e := range golden {
		switch {
		case e.Task == EnvTask:
			if !rc.envKeys[e.Key] {
				t.Errorf("эталон, строка %d: ключа platform-ci env %s нет в README", e.Line, e.Key)
			}
			goldenKeys[EnvTask+" "+e.Key] = true
		case e.Key != "":
			if !rc.keys[e.Path][e.Key] {
				t.Errorf("эталон, строка %d: ключа %s файла %s нет в таблице ключей README", e.Line, e.Key, e.Path)
			}
			goldenKeys[e.Path+" "+e.Key] = true
		default:
			readmeTasks, ok := rc.files[e.Path]
			if !ok {
				t.Errorf("эталон, строка %d: файла %s нет в таблице контракта README", e.Line, e.Path)
				break
			}
			tasks, known := goldenTaskTasks[e.Task]
			if !known {
				t.Errorf("эталон, строка %d: задача %s не сопоставлена с задачами Taskfile (goldenTaskTasks)", e.Line, e.Task)
				break
			}
			matched := false
			for _, tk := range tasks {
				if slices.Contains(readmeTasks, tk) {
					inGolden[tk+" "+e.Path] = true
					matched = true
				}
			}
			if !matched {
				t.Errorf("эталон, строка %d: файл %s у задачи %s (Taskfile: %v), а в README — у задач %v", e.Line, e.Path, e.Task, tasks, readmeTasks)
			}
			inGolden[e.Path] = true
		}
	}
	for file, tasks := range rc.files {
		for _, task := range tasks {
			if _, skip := notFixtureTasks[task]; skip {
				continue
			}
			if !inGolden[task+" "+file] {
				t.Errorf("README: файл %s задачи %s есть в таблице, но нет в эталоне у задачи, выполняющей %s", file, task, task)
			}
		}
	}
	for file, keys := range rc.keys {
		for k := range keys {
			if inGolden[file] && !goldenKeys[file+" "+k] {
				t.Errorf("README: ключ %s файла %s есть в таблице, но нет в эталоне", k, file)
			}
		}
	}
	for k := range rc.envKeys {
		if !goldenKeys[EnvTask+" "+k] {
			t.Errorf("README: ключ platform-ci env %s есть в таблице, но нет в эталоне", k)
		}
	}
}

func TestParse(t *testing.T) {
	g, err := Parse(strings.NewReader(`
# комментарий
fx lint a.sarif
fx proto summary/p.md?
only:github fx it i.env # только GitHub
only:github fx it i.env PLATFORM_CI_X # только GitHub
- env stdout PLATFORM_CI_HOST
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Fixture: "fx", Task: "lint", Path: "a.sarif", Line: 3},
		{Fixture: "fx", Task: "proto", Path: "summary/p.md", Optional: true, Line: 4},
		{Only: "github", Reason: "только GitHub", Fixture: "fx", Task: "it", Path: "i.env", Line: 5},
		{Only: "github", Reason: "только GitHub", Fixture: "fx", Task: "it", Path: "i.env", Key: "PLATFORM_CI_X", Line: 6},
		{Fixture: EnvFixture, Task: EnvTask, Path: EnvPath, Key: "PLATFORM_CI_HOST", Line: 7},
	}
	if !slices.Equal(g, want) {
		t.Fatalf("Parse:\n%+v\nwant\n%+v", g, want)
	}
	bad := map[string]string{
		"only:github fx t a.md":     "нет причины",
		"only:jenkins fx t a.md #x": "only:github или only:gitlab",
		"fx t":                      "ожидалось",
		"fx t a.md lowercase":       "PLATFORM_CI_",
		"fx t a.md PLATFORM_CI_X":   "только у *.env",
		"fx t .ci-out/a.md":         "относительно .ci-out/",
		"fx t a.env? PLATFORM_CI_X": "не у ключа",
		"- env a.md PLATFORM_CI_X":  "ключи platform-ci env",
		"Fx t a.md":                 "строчные",
		"fx t a.md\nfx t a.md":      "повтор строки 1",
		"fx t a.env PLATFORM_CI_X":  "у ключа PLATFORM_CI_X нет строки файла «fx t a.env»",
		"fx t a.env\nonly:github fx t a.env PLATFORM_CI_X # r": "нет строки файла «only:github fx t a.env»",
		"fx t a.env\nfx u a.env PLATFORM_CI_X":                 "нет строки файла «fx u a.env»",
	}
	for src, want := range bad {
		if _, err := Parse(strings.NewReader(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q): ошибка %v, want %q", src, err, want)
		}
	}
}

func TestGitHubArtifact(t *testing.T) {
	cases := map[string][2]string{
		"library-lint":             {"go-library", "lint"},
		"library-test-go1.26.12":   {"go-library", "test"},
		"service-test-integration": {"go-service", "test-integration"},
		"service-image":            {"go-service", "image"},
		"service-image-publish":    {"go-service", "image"},
		"platform-upgrade":         {"go-service", "platform-upgrade"},
	}
	for name, want := range cases {
		fx, task, ok := githubArtifact(name)
		if !ok || [2]string{fx, task} != want {
			t.Errorf("%s: %s %s %v, want %v", name, fx, task, ok, want)
		}
	}
	for _, name := range []string{"root-lint", "library-", "other"} {
		if _, _, ok := githubArtifact(name); ok {
			t.Errorf("%s: сопоставлен, а не должен", name)
		}
	}
}

// writeTree создаёт файлы (путь → содержимое) под root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const testGolden = `
- env stdout PLATFORM_CI_HOST
- env stdout PLATFORM_CI_SHA
go-library lint lint.sarif
go-library lint lint.codeclimate.json
go-library test junit.xml
go-library test-integration junit-integration.xml
only:github go-library test-integration integration.env # has-integration только на GitHub
only:github go-library test-integration integration.env PLATFORM_CI_HAS_INTEGRATION # то же
only:gitlab go-library lint summary/gl.md # только GitLab
go-library lint summary/maybe.md?
`

func envLines(host string) []string {
	return []string{"PLATFORM_CI_HOST=" + host, "PLATFORM_CI_SHA=abc"}
}

func mustParse(t *testing.T, src string) []Entry {
	t.Helper()
	g, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func assertMsgs(t *testing.T, got []string, want ...string) {
	t.Helper()
	all := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("нет %q в:\n%s", w, all)
		}
	}
	if len(got) != len(want) {
		t.Errorf("сообщений %d, want %d:\n%s", len(got), len(want), all)
	}
}

func TestCompareGitHub(t *testing.T) {
	g := mustParse(t, testGolden)
	good := map[string]string{
		"library-lint/lint.sarif":                        "{}",
		"library-lint/lint.codeclimate.json":             "[]",
		"library-test-go1.26.12/junit.xml":               "<x/>",
		"library-test-go1.27.5/junit.xml":                "<x/>",
		"library-test-integration/junit-integration.xml": "<x/>",
		"library-test-integration/integration.env":       "PLATFORM_CI_HAS_INTEGRATION=true\n",
	}
	t.Run("совпадение; only:gitlab не требуется; ? не требуется", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		assertMsgs(t, compare(g, "github", dir, envLines("github")))
	})
	t.Run("недостающий и лишний путь и ключ", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		_ = os.Remove(filepath.Join(dir, "library-lint", "lint.codeclimate.json"))
		writeTree(t, dir, map[string]string{
			"library-test-go1.27.5/extra.txt":          "x",
			"library-test-integration/integration.env": "PLATFORM_CI_OTHER=1\n",
		})
		assertMsgs(t, compare(g, "github", dir, envLines("github")),
			"github: фикстура go-library, задача lint (артефакт library-lint): нет .ci-out/lint.codeclimate.json",
			"github: фикстура go-library, задача test (артефакт library-test-go1.27.5): лишний .ci-out/extra.txt",
			"github: фикстура go-library, задача test-integration (артефакт library-test-integration): в .ci-out/integration.env нет ключа PLATFORM_CI_HAS_INTEGRATION",
			"в .ci-out/integration.env лишний ключ PLATFORM_CI_OTHER",
		)
	})
	t.Run("нет артефакта задачи, файл задачи без строк, неизвестный артефакт", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		_ = os.RemoveAll(filepath.Join(dir, "library-test-integration"))
		writeTree(t, dir, map[string]string{"library-vuln/v.txt": "x", "mystery/a": "x"})
		assertMsgs(t, compare(g, "github", dir, envLines("github")),
			"github: фикстура go-library, задача test-integration: нет артефакта",
			"github: фикстура go-library, задача vuln (артефакт library-vuln): лишний .ci-out/v.txt",
			"github: артефакт mystery: имя не сопоставлено",
		)
	})
	t.Run("ключи platform-ci env и HOST", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		assertMsgs(t, compare(g, "github", dir, []string{"PLATFORM_CI_HOST=local", "PLATFORM_CI_NEW=1"}),
			"github: задача env: в вывод platform-ci env нет ключа PLATFORM_CI_SHA",
			"github: задача env: в вывод platform-ci env лишний ключ PLATFORM_CI_NEW",
			"github: задача env: PLATFORM_CI_HOST=local, ожидалось github",
		)
	})
}

func TestCompareGitLab(t *testing.T) {
	g := mustParse(t, testGolden)
	good := map[string]string{
		"go-library/.ci-out/lint.sarif":            "{}",
		"go-library/.ci-out/lint.codeclimate.json": "[]",
		"go-library/.ci-out/junit.xml":             "<x/>",
		"go-library/.ci-out/junit-integration.xml": "<x/>",
		"go-library/.ci-out/summary/gl.md":         "x",
		"go-library/.ci-out/summary/maybe.md":      "x",
	}
	t.Run("совпадение по объединению задач фикстуры; only:github не требуется", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		assertMsgs(t, compare(g, "gitlab", dir, envLines("gitlab")))
	})
	t.Run("недостающий и лишний путь; only:github на gitlab — лишний", func(t *testing.T) {
		dir := t.TempDir()
		writeTree(t, dir, good)
		_ = os.Remove(filepath.Join(dir, "go-library", ".ci-out", "lint.codeclimate.json"))
		_ = os.Remove(filepath.Join(dir, "go-library", ".ci-out", "summary", "gl.md"))
		writeTree(t, dir, map[string]string{"go-library/.ci-out/integration.env": "PLATFORM_CI_HAS_INTEGRATION=true\n"})
		assertMsgs(t, compare(g, "gitlab", dir, envLines("gitlab")),
			"gitlab: фикстура go-library: нет .ci-out/lint.codeclimate.json",
			"gitlab: фикстура go-library: нет .ci-out/summary/gl.md",
			"gitlab: фикстура go-library: лишний .ci-out/integration.env",
		)
	})
	t.Run("нет каталога фикстуры", func(t *testing.T) {
		msgs := compare(g, "gitlab", t.TempDir(), envLines("gitlab"))
		if len(msgs) != 5 || !strings.Contains(msgs[0], "gitlab: фикстура go-library: нет .ci-out/") {
			t.Fatalf("%q", msgs)
		}
	})
	t.Run("неизвестный ci", func(t *testing.T) {
		assertMsgs(t, compare(g, "jenkins", t.TempDir(), nil), `ci "jenkins": ожидалось github или gitlab`)
	})
}

// Compare берёт ключи из настоящего platform-ci env (окружение теста — как локальный запуск).
func TestCompareRunsPlatformCIEnv(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITLAB_CI", "")
	golden, err := ParseFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range Compare(golden, "github", t.TempDir()) {
		if strings.Contains(m, "задача env") {
			t.Errorf("ключи platform-ci env расходятся с эталоном: %s", m)
		}
	}
}
