package workflows

// Проверки компонентов GitLab CI/CD (templates/): тонкость script, одинаковость общей скрытой
// задачи .platform-ci-go. Правила те же, что для run: адаптера GitHub (см. workflows_test.go).

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const templatesDir = "../../templates"

// components — компоненты GitLab; имя файла (без .yml) совпадает с именем workflow GitHub.
var components = []string{"go-library", "go-service", "release", "platform-upgrade"}

// component — разобранный файл templates/<имя>.yml: spec.inputs и тело (после «---»).
type component struct {
	Inputs map[string]map[string]any
	Body   map[string]any
	Raw    string
}

func parseComponent(src string) (component, error) {
	c := component{Raw: src}
	dec := yaml.NewDecoder(strings.NewReader(src))
	var spec struct {
		Spec struct {
			Inputs map[string]map[string]any `yaml:"inputs"`
		} `yaml:"spec"`
	}
	if err := dec.Decode(&spec); err != nil {
		return c, fmt.Errorf("spec: %w", err)
	}
	c.Inputs = spec.Spec.Inputs
	if err := dec.Decode(&c.Body); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("тело: %w", err)
	}
	return c, nil
}

func loadComponents(t *testing.T) map[string]component {
	t.Helper()
	out := map[string]component{}
	for _, n := range components {
		b, err := os.ReadFile(filepath.Join(templatesDir, n+".yml"))
		if err != nil {
			t.Fatal(err)
		}
		c, err := parseComponent(string(b))
		if err != nil {
			t.Fatalf("%s.yml: %v", n, err)
		}
		out[n] = c
	}
	return out
}

// scriptKeys — ключи задачи GitLab со списками команд.
var scriptKeys = []string{"before_script", "script", "after_script"}

// scriptLines — команды задачи по ключу; элемент-список (!reference [задача, ключ]) раскрывается
// в команды указанной задачи.
func scriptLines(body map[string]any, job map[string]any, key string, depth int) []string {
	list, _ := job[key].([]any)
	var out []string
	for _, e := range list {
		switch v := e.(type) {
		case string:
			out = append(out, v)
		case []any:
			if depth > 5 || len(v) != 2 {
				continue
			}
			name, _ := v[0].(string)
			k, _ := v[1].(string)
			if target, ok := body[name].(map[string]any); ok {
				out = append(out, scriptLines(body, target, k, depth+1)...)
			}
		}
	}
	return out
}

// templateErrors — нарушения тонкости в script/before_script/after_script всех задач (в том числе
// скрытых; extends раскрывать не нужно: проверяется каждая задача со своими командами, а
// !reference раскрывается). Одна команда — одна строка, плюс запрет «|» и «$[[».
// Второе значение — число проверенных команд.
func templateErrors(name string, body map[string]any) ([]string, int) {
	var errs []string
	checked := 0
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, jn := range keys {
		job, ok := body[jn].(map[string]any)
		if !ok {
			continue
		}
		for _, sk := range scriptKeys {
			for i, line := range scriptLines(body, job, sk, 0) {
				checked++
				cmd := strings.TrimSpace(strings.ReplaceAll(line, "\\\n", " "))
				bad := violations(cmd)
				if strings.Contains(cmd, "|") {
					bad = append(bad, "|")
				}
				if strings.Contains(cmd, "$[[") {
					bad = append(bad, "$[[")
				}
				if len(bad) != 0 {
					errs = append(errs, fmt.Sprintf("%s: задача %s, %s[%d]: %v — перенесите логику в platform-ci или Taskfile:\n%s", name, jn, sk, i+1, bad, line))
				}
				if strings.Contains(cmd, "\n") {
					errs = append(errs, fmt.Sprintf("%s: задача %s, %s[%d]: больше одной команды", name, jn, sk, i+1))
				}
			}
		}
	}
	return errs, checked
}

// TestThinTemplates — тест тонкости компонентов GitLab: в script нет логики.
func TestThinTemplates(t *testing.T) {
	total := 0
	for _, n := range components {
		c := loadComponents(t)[n]
		errs, k := templateErrors(n+".yml", c.Body)
		total += k
		for _, e := range errs {
			t.Error(e)
		}
	}
	if total == 0 {
		t.Fatal("не проверено ни одной команды — тест ничего не видит")
	}
}

// Отрицательные и положительные случаи на встроенном YAML.
func TestThinTemplatesFixtures(t *testing.T) {
	const src = `
spec:
  inputs:
    x: {default: ""}
---
.base:
  before_script:
    - echo "$A  f" >/tmp/f
good:
  script:
    - !reference [.base, before_script]
    - task lint
bad:
  script:
    - a && b
    - x | y
    - echo $[[ inputs.x ]]
    - |
      task lint
      task test
  before_script:
    - !reference [.base, before_script]
    - v=$(cat f)
`
	c, err := parseComponent(src)
	if err != nil {
		t.Fatal(err)
	}
	errs, n := templateErrors("fixture.yml", c.Body)
	if n != 9 {
		t.Fatalf("проверено команд %d, want 9", n)
	}
	got := strings.Join(errs, "\n")
	for _, want := range []string{"задача bad, script[1]: [&&]", "script[2]: [|]", "script[3]: [$[[]", "script[4]: больше одной команды", "before_script[2]: [$(]"} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	if strings.Contains(got, "задача good") || strings.Contains(got, "задача .base") {
		t.Errorf("ложное срабатывание:\n%s", got)
	}
}

// Общая скрытая задача .platform-ci-go скопирована во все компоненты (они самодостаточны) —
// расхождение копий означает разное поведение задач одного пайплайна.
func TestPlatformCIGoIdentical(t *testing.T) {
	all := loadComponents(t)
	first := all[components[0]].Body[".platform-ci-go"]
	if first == nil {
		t.Fatalf("%s.yml: нет .platform-ci-go", components[0])
	}
	for _, n := range components[1:] {
		got := all[n].Body[".platform-ci-go"]
		if !reflect.DeepEqual(first, got) {
			t.Errorf("%s.yml: .platform-ci-go отличается от %s.yml", n, components[0])
		}
	}
}
