// Package workflows — статические проверки .github/workflows, которых нет в actionlint и zizmor,
// и тест тонкости адаптера GitHub.
//
// Тонкость: логика платформы живёт в CLI platform-ci и Taskfile, а reusable workflows только
// организуют задачи. Поэтому в run: reusable workflows запрещены управляющие конструкции и
// обработка данных оболочкой: if, case, for, while, jq, sed, awk, ;, &&, || (и «|| true»), $(,
// обратные кавычки и ${{ (выражение в run: — ещё и путь для инъекций: значения передаются через env:).
// Проверяется только run:. Выражения в if, outputs, with, env и strategy — язык адаптера
// (условия запуска, права, кэш, матрица, проводка выходов), их тест не трогает.
// ci.yml самого репозитория — не адаптер, а проверки адаптера, и из теста тонкости исключён.
package workflows

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const dir = "../../.github/workflows"

// workflow — нужная тестам часть файла workflow.
type workflow struct {
	On struct {
		WorkflowCall *struct {
			Inputs map[string]any `yaml:"inputs"`
		} `yaml:"workflow_call"`
	} `yaml:"on"`
	Env  map[string]any `yaml:"env"`
	Jobs map[string]job `yaml:"jobs"`
}

type job struct {
	RunsOn      any            `yaml:"runs-on"`
	Uses        string         `yaml:"uses"`
	If          string         `yaml:"if"`
	With        map[string]any `yaml:"with"`
	Secrets     map[string]any `yaml:"secrets"`
	Needs       any            `yaml:"needs"`
	Permissions any            `yaml:"permissions"`
	Concurrency any            `yaml:"concurrency"`
	Env         map[string]any `yaml:"env"`
	Steps       []step         `yaml:"steps"`
}

type step struct {
	Name string         `yaml:"name"`
	ID   string         `yaml:"id"`
	If   string         `yaml:"if"`
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
	Env  map[string]any `yaml:"env"`
}

func load(t *testing.T) map[string]workflow {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("нет workflows в %s: %v", dir, err)
	}
	out := map[string]workflow{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var w workflow
		if err := yaml.Unmarshal(b, &w); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[filepath.Base(f)] = w
	}
	return out
}

func reusable(w workflow) bool { return w.On.WorkflowCall != nil }

func sortedNames(m map[string]workflow) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// forbidden — запрещённое в run: reusable workflows; слова — целиком, остальное — подстрокой.
var forbidden = []struct {
	name string
	re   *regexp.Regexp
}{
	{"if", regexp.MustCompile(`(^|[^\w-])if([^\w-]|$)`)},
	{"case", regexp.MustCompile(`(^|[^\w-])case([^\w-]|$)`)},
	{"for", regexp.MustCompile(`(^|[^\w-])for([^\w-]|$)`)},
	{"while", regexp.MustCompile(`(^|[^\w-])while([^\w-]|$)`)},
	{"jq", regexp.MustCompile(`(^|[^\w-])jq([^\w-]|$)`)},
	{"sed", regexp.MustCompile(`(^|[^\w-])sed([^\w-]|$)`)},
	{"awk", regexp.MustCompile(`(^|[^\w-])awk([^\w-]|$)`)},
	{";", regexp.MustCompile(`;`)},
	{"&&", regexp.MustCompile(`&&`)},
	{"||", regexp.MustCompile(`\|\|`)},
	{"$(", regexp.MustCompile(`\$\(`)},
	{"`", regexp.MustCompile("`")},
	{"${{", regexp.MustCompile(`\$\{\{`)},
}

// violations — запрещённые конструкции в тексте команды run:.
func violations(run string) []string {
	var bad []string
	for _, f := range forbidden {
		if f.re.MatchString(run) {
			bad = append(bad, f.name)
		}
	}
	return bad
}

func TestViolations(t *testing.T) {
	ok := []string{
		`task --trusted-hosts "$TRUSTED_HOSTS" lint`,
		`cat .ci-out/summary/test.md >>"$GITHUB_STEP_SUMMARY"`,
		`task test-integration`, `echo "Go — матрица $GO_VERSIONS"`,
		`gh workflow run "$DISPATCH_WORKFLOW" --ref "$VERSION"`,
		`task proto-breaking --if-x`, // слово внутри имени флага — не if
	}
	for _, r := range ok {
		if v := violations(r); len(v) != 0 {
			t.Errorf("%q: ложное срабатывание %v", r, v)
		}
	}
	bad := map[string]string{
		"if [ -z x ]; then exit 1; fi": "if", "case $a in x) ;; esac": "case", "for f in *; do :; done": "for",
		"while read l; do :; done": "while", "gh api x | jq .a": "jq", "sed s/a/b/": "sed", "awk '{print}'": "awk",
		"a; b": ";", "a && b": "&&", "task x || true": "||", "v=$(cat f)": "$(", "v=`cat f`": "`",
		"echo ${{ inputs.x }}": "${{",
	}
	for r, want := range bad {
		if v := violations(r); !slices.Contains(v, want) {
			t.Errorf("%q: нет %q в %v", r, want, v)
		}
	}
}

// thinErrors — нарушения тонкости в run: одного workflow: одна команда (одна строка или продолжение
// «\» в конце строки) без запрещённых конструкций. Второе значение — число проверенных run:.
func thinErrors(name string, w workflow) ([]string, int) {
	var errs []string
	checked := 0
	jobs := make([]string, 0, len(w.Jobs))
	for jn := range w.Jobs {
		jobs = append(jobs, jn)
	}
	sort.Strings(jobs)
	for _, jn := range jobs {
		for i, s := range w.Jobs[jn].Steps {
			if s.Run == "" {
				continue
			}
			checked++
			run := strings.TrimSpace(strings.ReplaceAll(s.Run, "\\\n", " "))
			if v := violations(run); len(v) != 0 {
				errs = append(errs, fmt.Sprintf("%s: задача %s, шаг %d (%s): в run: %v — перенесите логику в platform-ci или Taskfile:\n%s",
					name, jn, i+1, s.Name, v, s.Run))
			}
			if strings.Contains(run, "\n") {
				errs = append(errs, fmt.Sprintf("%s: задача %s, шаг %d (%s): в run: больше одной команды", name, jn, i+1, s.Name))
			}
		}
	}
	return errs, checked
}

// TestThin — тест тонкости: в run: reusable workflows нет логики (см. комментарий пакета).
func TestThin(t *testing.T) {
	all := load(t)
	total := 0
	for _, name := range sortedNames(all) {
		w := all[name]
		if !reusable(w) || name == "ci.yml" {
			continue
		}
		errs, n := thinErrors(name, w)
		total += n
		for _, e := range errs {
			t.Error(e)
		}
	}
	if total == 0 {
		t.Fatal("не проверено ни одного run: — тест ничего не видит")
	}
}

// Отрицательные и положительные случаи на встроенном YAML.
func TestThinFixtures(t *testing.T) {
	const src = `
on: {workflow_call: {}}
jobs:
  good:
    steps:
      - run: task lint
      - run: |
          task release-check VERSION="$VERSION" \
            BRANCH=main
      - uses: actions/checkout@v7
  bad:
    steps:
      - name: two
        run: |
          task lint
          task test
      - name: guard
        run: task vuln || true
      - name: expr
        run: echo ${{ inputs.x }}
      - name: shell
        run: |
          if [ -n "$X" ]; then
            task image
          fi
`
	var w workflow
	if err := yaml.Unmarshal([]byte(src), &w); err != nil {
		t.Fatal(err)
	}
	errs, n := thinErrors("fixture.yml", w)
	if n != 6 {
		t.Fatalf("проверено run: %d, want 6", n)
	}
	got := strings.Join(errs, "\n")
	for _, want := range []string{"шаг 1 (two): в run: больше одной команды", "(guard): в run: [||]", "(expr): в run: [${{]", "(shell): в run: [if ;]"} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	if strings.Contains(got, "задача good") {
		t.Errorf("ложное срабатывание на good:\n%s", got)
	}
}

// В jobs.<id>.concurrency github.job пуст (контекст доступен только в шагах): группы всех задач
// совпали бы, и задачи отменяли бы друг друга.
func TestConcurrencyWithoutGithubJob(t *testing.T) {
	for name, w := range load(t) {
		for jn, j := range w.Jobs {
			b, _ := yaml.Marshal(j.Concurrency)
			if strings.Contains(string(b), "github.job") {
				t.Errorf("%s: задача %s: github.job в concurrency (используйте имя задачи строкой)", name, jn)
			}
		}
	}
}

// В reusable workflow соседний workflow вызывается только через $/: ./ при вызове из другого
// репозитория указывает не на go-platform-ci той же версии.
func TestReusableCallsSiblingsViaDollar(t *testing.T) {
	for name, w := range load(t) {
		if !reusable(w) {
			continue
		}
		for jn, j := range w.Jobs {
			if strings.HasPrefix(j.Uses, "./") {
				t.Errorf("%s: задача %s: uses: %s (используйте $/)", name, jn, j.Uses)
			}
			for _, s := range j.Steps {
				if strings.HasPrefix(s.Uses, "./") {
					t.Errorf("%s: задача %s: шаг uses: %s (используйте $/)", name, jn, s.Uses)
				}
			}
		}
	}
}

// Ключи with: у вызовов соседних workflow ($/ или ./) — входы вызываемого: actionlint вызовы через
// $/ не проверяет.
func TestSiblingCallInputs(t *testing.T) {
	all := load(t)
	re := regexp.MustCompile(`^[$.]/\.github/workflows/([^/@]+)$`)
	for name, w := range all {
		for jn, j := range w.Jobs {
			m := re.FindStringSubmatch(j.Uses)
			if m == nil {
				continue
			}
			target, ok := all[m[1]]
			if !ok || !reusable(target) {
				t.Errorf("%s: задача %s: %s — нет такого reusable workflow", name, jn, m[1])
				continue
			}
			for k := range j.With {
				if _, ok := target.On.WorkflowCall.Inputs[k]; !ok {
					t.Errorf("%s: задача %s: входа %s нет в %s", name, jn, k, m[1])
				}
			}
		}
	}
}

// ci-ok (единственная обязательная проверка) ждёт все остальные задачи ci.yml.
func TestCIOkNeedsAll(t *testing.T) {
	ci := load(t)["ci.yml"]
	var needs []string
	switch v := ci.Jobs["ci-ok"].Needs.(type) {
	case []any:
		for _, n := range v {
			needs = append(needs, n.(string))
		}
	case string:
		needs = []string{v}
	}
	for jn := range ci.Jobs {
		if jn != "ci-ok" && !slices.Contains(needs, jn) {
			t.Errorf("ci.yml: задачи %s нет в ci-ok.needs", jn)
		}
	}
}

// Группы concurrency отправки main и отправки тега различаются: в общей группе GitHub держит не больше
// одного ожидающего запуска, и push в main отменил бы ожидающую отправку тега выпуска.
func TestMirrorConcurrencyGroupsDiffer(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	type conc struct {
		Group string `yaml:"group"`
	}
	var m struct {
		Concurrency conc `yaml:"concurrency"`
	}
	if err := yaml.Unmarshal(read("mirror.yml"), &m); err != nil {
		t.Fatal(err)
	}
	var r struct {
		Jobs map[string]struct {
			Concurrency conc `yaml:"concurrency"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(read("release-ci.yml"), &r); err != nil {
		t.Fatal(err)
	}
	tag := r.Jobs["mirror"].Concurrency.Group
	if m.Concurrency.Group == "" {
		t.Fatal("в mirror.yml нет concurrency.group")
	}
	if tag != "" && tag == m.Concurrency.Group {
		t.Errorf("группа %q общая у mirror.yml и release-ci.yml", tag)
	}
}

// toolBuildRe — сборка или запуск Go-пакета (go install/go run): инструменты ставит platform-ci tool
// по манифесту, а сам platform-ci — ci-install из выпуска.
var toolBuildRe = regexp.MustCompile(`(^|[^\w-])go\s+(install|run)([^\w-]|$)`)

// curlRe и taskArchiveRe — curl допускается только для архива Task: без Task нет и platform-ci.
var (
	curlRe        = regexp.MustCompile(`(^|[^\w-])curl([^\w-]|$)`)
	taskArchiveRe = regexp.MustCompile(`https://github\.com/go-task/task/releases/download/`)
)

// stripComment убирает комментарий YAML: # в начале строки или после пробела и вне кавычек.
// # внутри кавычек («echo "a #b"») — часть команды, и то, что идёт после него, проверяется.
func stripComment(line string) string {
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return line[:i]
		}
	}
	return line
}

// toolBuildErrors — строки файла (без комментариев), которые собирают инструмент из исходников
// или скачивают curl что-то, кроме архива Task.
func toolBuildErrors(name, src string) []string {
	var errs []string
	for i, line := range strings.Split(src, "\n") {
		code := strings.TrimSpace(stripComment(line))
		if toolBuildRe.MatchString(code) {
			errs = append(errs, fmt.Sprintf("%s:%d: go install/go run — инструменты ставит platform-ci tool, platform-ci — ci-install:\n%s", name, i+1, code))
		}
		if curlRe.MatchString(code) && !taskArchiveRe.MatchString(code) {
			errs = append(errs, fmt.Sprintf("%s:%d: curl разрешён только для архива Task:\n%s", name, i+1, code))
		}
	}
	return errs
}

// TestThinNoToolBuilds — в .github/workflows/ и templates/ нет go install/go run пакетов и нет curl,
// кроме архива Task: инструменты и platform-ci скачиваются по манифесту и из выпуска (Taskfile, CLI).
func TestThinNoToolBuilds(t *testing.T) {
	var files []string
	for _, d := range []string{dir, templatesDir} {
		m, err := filepath.Glob(filepath.Join(d, "*.yml"))
		if err != nil || len(m) == 0 {
			t.Fatalf("нет файлов в %s: %v", d, err)
		}
		files = append(files, m...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range toolBuildErrors(filepath.Base(f), string(b)) {
			t.Error(e)
		}
	}
}

func TestThinNoToolBuildsFixtures(t *testing.T) {
	const src = `# go install в комментарии — можно
- run: task lint
- curl -fsSLo /tmp/task.tar.gz "https://github.com/go-task/task/releases/download/v3.55.0/task_linux_amd64.tar.gz"
- run: go install golang.org/x/vuln/cmd/govulncheck@v1.1.4
- run: go run github.com/a/b@v1 x
- curl -fsSL https://example.com/tool.tar.gz
- run: task go-install-x # имя задачи — не go install
- run: echo "a #b" && go run github.com/a/b@v1
- run: echo 'a #b' && curl -fsSL https://example.com/x # комментарий
`
	got := strings.Join(toolBuildErrors("f.yml", src), "\n")
	for _, want := range []string{"f.yml:4: go install", "f.yml:5: go install/go run", "f.yml:6: curl", "f.yml:8: go install/go run", "f.yml:9: curl"} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	for _, line := range []string{"f.yml:1:", "f.yml:2:", "f.yml:3:", "f.yml:7:"} {
		if strings.Contains(got, line) {
			t.Errorf("ложное срабатывание %s:\n%s", line, got)
		}
	}
}

// setupGoVersion — go-version шага actions/setup-go задачи job; ${{ env.X }} раскрывается из env workflow.
func setupGoVersion(t *testing.T, name string, w workflow, jn string) string {
	t.Helper()
	j, ok := w.Jobs[jn]
	if !ok {
		t.Fatalf("%s: нет задачи %s", name, jn)
	}
	for _, s := range j.Steps {
		if !strings.HasPrefix(s.Uses, "actions/setup-go@") {
			continue
		}
		v := fmt.Sprint(s.With["go-version"])
		if m := regexp.MustCompile(`^\$\{\{\s*env\.(\w+)\s*\}\}$`).FindStringSubmatch(v); m != nil {
			v = fmt.Sprint(w.Env[m[1]])
		}
		return v
	}
	t.Fatalf("%s: в задаче %s нет actions/setup-go", name, jn)
	return ""
}

// TestReleaseGoVersionPinned — бинарники выпуска собираются (release-ci.yml → dist), пробно собираются
// до выпуска (ci.yml, dist-dry-run) и пересобираются для сверки (ci.yml, release-assets) одной точной
// версией Go, равной DIST_GO_VERSION корневого Taskfile: иначе dist откажет или сверка воспроизводимости
// упадёт ложно. Все три литерала — golang-version
// Renovate, одна группа «go toolchain» в renovate/default.json.
func TestReleaseGoVersionPinned(t *testing.T) {
	var tf struct {
		Vars map[string]any `yaml:"vars"`
	}
	b, err := os.ReadFile("../../Taskfile.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &tf); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint(tf.Vars["DIST_GO_VERSION"])
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(want) {
		t.Fatalf("Taskfile.yml: DIST_GO_VERSION = %q, нужна точная версия X.Y.Z", want)
	}
	all := load(t)
	if got := fmt.Sprint(all["release-ci.yml"].Jobs["release"].With["go-version"]); got != want {
		t.Errorf("release-ci.yml: release.with.go-version = %q, DIST_GO_VERSION = %q", got, want)
	}
	for _, job := range []string{"release-assets", "dist-dry-run"} {
		if got := setupGoVersion(t, "ci.yml", all["ci.yml"], job); got != want {
			t.Errorf("ci.yml: %s: go-version = %q, DIST_GO_VERSION = %q", job, got, want)
		}
	}
}

// TestReleaseAssetsWiring — шаг assets-task в release.yml работает без токена, а release-publish
// получает каталог вложений; release-ci.yml собирает вложения задачей dist; release-assets в ci.yml —
// только на теге и с правом только на чтение.
func TestReleaseAssetsWiring(t *testing.T) {
	all := load(t)
	pub := all["release.yml"].Jobs["publish"]
	assets, publish := -1, -1
	for i, s := range pub.Steps {
		switch {
		case strings.Contains(s.Run, `"$ASSETS_TASK"`):
			assets = i
			if !strings.Contains(s.If, "inputs.assets-task != ''") {
				t.Errorf("release.yml: шаг assets-task без условия на вход: if: %q", s.If)
			}
			// Токен шагу достаётся и из env задачи, и из env workflow. Исключение — токен приватных модулей
			// go-private-token: он только на чтение репозиториев модулей, а сборке вложений модули нужны.
			for where, env := range map[string]map[string]any{"шага": s.Env, "задачи publish": pub.Env, "workflow": all["release.yml"].Env} {
				for k, v := range env {
					val := fmt.Sprint(v)
					if goPrivateEnv[k] == val {
						continue
					}
					if strings.Contains(k, "TOKEN") || strings.Contains(val, "token") || strings.Contains(val, "secrets.") {
						t.Errorf("release.yml: шаг assets-task получает токен из env %s: %s=%s", where, k, val)
					}
				}
			}
		case strings.Contains(s.Run, "release-publish"):
			publish = i
			if !strings.Contains(s.Run, `ASSETS_DIR="$ASSETS_DIR"`) || !strings.Contains(fmt.Sprint(s.Env["ASSETS_DIR"]), "'dist'") {
				t.Errorf("release.yml: release-publish не получает ASSETS_DIR=dist: env %v, run %q", s.Env, s.Run)
			}
		}
	}
	if assets < 0 || publish < 0 || assets > publish {
		t.Errorf("release.yml: шаг assets-task (%d) должен идти до release-publish (%d)", assets, publish)
	}
	if got := fmt.Sprint(all["release-ci.yml"].Jobs["release"].With["assets-task"]); got != "dist" {
		t.Errorf("release-ci.yml: assets-task = %q, want dist", got)
	}
	ra, ok := all["ci.yml"].Jobs["release-assets"]
	if !ok {
		t.Fatal("ci.yml: нет задачи release-assets")
	}
	if !strings.Contains(ra.If, "startsWith(github.ref, 'refs/tags/v')") {
		t.Errorf("ci.yml: release-assets не ограничена тегом: if: %q", ra.If)
	}
	if p, _ := yaml.Marshal(ra.Permissions); strings.TrimSpace(string(p)) != "contents: read" {
		t.Errorf("ci.yml: release-assets: permissions %s, want только contents: read", p)
	}
}

// Метки раннеров. Версию ОС задач выбирает ci: все задачи — на runnerLabel. Итоговая задача ci-ok
// (здесь и у потребителей, пример README) — на метке без версии ubuntu-slim: ей хватает bash и jq,
// а Renovate не предлагает обновить метку без версии, и ci-ok потребителя не расходится с ci.
const (
	runnerLabel   = "ubuntu-26.04"
	ciOkRunner    = "ubuntu-slim"
	readmeExample = "../../README.md"
)

func TestRunnerLabels(t *testing.T) {
	for _, name := range sortedNames(load(t)) {
		w := load(t)[name]
		for jn, j := range w.Jobs {
			if j.Uses != "" {
				continue
			}
			want := runnerLabel
			if jn == "ci-ok" {
				want = ciOkRunner
			}
			if got, _ := j.RunsOn.(string); got != want {
				t.Errorf("%s: задача %s: runs-on %v, ожидалось %s", name, jn, j.RunsOn, want)
			}
		}
	}
	readme, err := os.ReadFile(readmeExample)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)\n  ci-ok:\n.*?runs-on: (\S+)`).FindStringSubmatch(string(readme))
	if m == nil || m[1] != ciOkRunner {
		t.Errorf("README: пример ci-ok потребителя должен идти на %s, найдено %v", ciOkRunner, m)
	}
}

// goPrivateEnv — env приватных модулей на уровне workflow (go-library.yml, go-service.yml; в release.yml —
// GOPRIVATE на уровне workflow, остальное — у шага assets-task):
// значения дословно. Токен — только в PLATFORM_CI_GO_PRIVATE_TOKEN, git получает его от помощника учётных
// данных, привязанного к серверу хостинга.
var goPrivateEnv = map[string]string{
	"GOPRIVATE":                    "${{ inputs.go-private }}",
	"PLATFORM_CI_GO_PRIVATE_TOKEN": "${{ secrets.go-private-token }}",
	"GIT_CONFIG_COUNT":             "${{ secrets.go-private-token != '' && '1' || '0' }}",
	"GIT_CONFIG_KEY_0":             "credential.${{ github.server_url }}.helper",
	"GIT_CONFIG_VALUE_0":           goPrivateHelper,
}

// goPrivateHelper — помощник учётных данных git: отвечает только на get, токен берёт из окружения.
const goPrivateHelper = `!f() { test "$1" = get || exit 0; echo username=x-access-token; echo "password=$PLATFORM_CI_GO_PRIVATE_TOKEN"; }; f`

// TestGoPrivateEnv — env приватных модулей одинаков во всех workflows, где качаются модули; go-service
// передаёт вход и секрет вложенному go-library.
func TestGoPrivateEnv(t *testing.T) {
	all := load(t)
	for _, f := range []string{"go-library.yml", "go-service.yml"} {
		for k, want := range goPrivateEnv {
			if got := fmt.Sprint(all[f].Env[k]); got != want {
				t.Errorf("%s: env %s = %q, ожидалось %q", f, k, got, want)
			}
		}
	}
	// release.yml: GOPRIVATE — всему workflow, токен — только шагу assets-task (в задаче publish есть
	// токен с правом записи, остальным шагам модули не нужны).
	rel := all["release.yml"]
	if got := fmt.Sprint(rel.Env["GOPRIVATE"]); got != goPrivateEnv["GOPRIVATE"] {
		t.Errorf("release.yml: env GOPRIVATE = %q", got)
	}
	for name, j := range rel.Jobs {
		for k := range goPrivateEnv {
			if k == "GOPRIVATE" {
				continue
			}
			if _, ok := rel.Env[k]; ok {
				t.Errorf("release.yml: %s в env workflow", k)
			}
			if _, ok := j.Env[k]; ok {
				t.Errorf("release.yml: %s в env задачи %s", k, name)
			}
			for _, st := range j.Steps {
				_, ok := st.Env[k]
				assets := strings.Contains(st.Run, `"$ASSETS_TASK"`)
				if ok != assets {
					t.Errorf("release.yml: задача %s, шаг %q: %s в env — %v", name, st.Name, k, ok)
				}
				if assets && fmt.Sprint(st.Env[k]) != goPrivateEnv[k] {
					t.Errorf("release.yml: шаг assets-task: %s = %q", k, st.Env[k])
				}
			}
		}
	}
	lib := all["go-service.yml"].Jobs["library"]
	if got := fmt.Sprint(lib.With["go-private"]); got != "${{ inputs.go-private }}" {
		t.Errorf("go-service.yml: library.with.go-private = %q", got)
	}
	if got := fmt.Sprint(lib.Secrets["go-private-token"]); got != "${{ secrets.go-private-token }}" {
		t.Errorf("go-service.yml: library.secrets.go-private-token = %q", got)
	}
}

// setupGoMatcher — регулярное выражение problem matcher «go» из matchers.json actions/setup-go
// (закреплённая версия v7.1.0, d8cbb8045d7f43706b9177cceb36c1f91a6644d5).
var setupGoMatcher = regexp.MustCompile(`^\s*(.+\.go):(?:(\d+):(\d+):)? (.*)`)

// TestLintSingleAnnotation — одна аннотация на замечание. Текстовый вывод golangci-lint подходит под
// matcher setup-go (так он давал аннотацию «G104: Errors unhandled (gosec)»), а lint-report даёт свою.
// Поэтому в задаче lint matcher снимается до task lint, а аннотации включены (LINT_ANNOTATIONS) всегда.
func TestLintSingleAnnotation(t *testing.T) {
	if !setupGoMatcher.MatchString("internal/app/lintprobe.go:7:2: G104: Errors unhandled (gosec)") {
		t.Fatal("строка golangci-lint не подходит под matcher setup-go: проверьте выражение")
	}
	lint := load(t)["go-library.yml"].Jobs["lint"]
	setupGo, removed, task := -1, -1, -1
	for i, s := range lint.Steps {
		switch {
		case strings.HasPrefix(s.Uses, "actions/setup-go@"):
			setupGo = i
		case s.Run == `echo "::remove-matcher owner=go::"`:
			removed = i
			if s.If != "" {
				t.Errorf("снятие matcher с условием %q", s.If)
			}
		case strings.Contains(s.Run, "task --trusted-hosts \"$TRUSTED_HOSTS\" lint "):
			task = i
			if !strings.Contains(s.Run, "LINT_ANNOTATIONS=10") {
				t.Errorf("task lint без LINT_ANNOTATIONS=10: %q", s.Run)
			}
		}
	}
	if setupGo < 0 || removed < setupGo || task < removed {
		t.Fatalf("порядок шагов: setup-go %d, remove-matcher %d, task lint %d", setupGo, removed, task)
	}
}
