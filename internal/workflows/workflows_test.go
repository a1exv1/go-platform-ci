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
	Jobs map[string]job `yaml:"jobs"`
}

type job struct {
	Uses        string         `yaml:"uses"`
	If          string         `yaml:"if"`
	With        map[string]any `yaml:"with"`
	Needs       any            `yaml:"needs"`
	Concurrency any            `yaml:"concurrency"`
	Steps       []step         `yaml:"steps"`
}

type step struct {
	Name string         `yaml:"name"`
	ID   string         `yaml:"id"`
	If   string         `yaml:"if"`
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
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
