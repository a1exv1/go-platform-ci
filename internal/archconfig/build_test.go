package archconfig

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const platform = `version: 3
workdir: .
allow:
  depOnAnyVendor: false
excludeFiles:
  - "^.*_test\\.go$"
components:
  main: { in: cmd/* }
  domain: { in: internal/domain }
  app: { in: internal/app }
deps:
  main:
    mayDependOn: [app, domain]
  app:
    mayDependOn: [domain]
`

type cfg struct {
	Version      int
	ExcludeFiles []string `yaml:"excludeFiles"`
	Components   map[string]struct{ In string }
	Deps         map[string]struct {
		MayDependOn []string `yaml:"mayDependOn"`
	}
}

func decode(t *testing.T, b []byte) cfg {
	t.Helper()
	var c cfg
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// Автор добавляет компонент и дописывает зависимости компонента платформы: словари вглубь, списки дописываются.
func TestBuildMerge(t *testing.T) {
	out, err := Build(Options{Platform: []byte(platform), Local: []byte(`components:
  report: { in: internal/report }
deps:
  app:
    mayDependOn: [report]
  report:
    mayDependOn: [domain]
excludeFiles:
  - "^.*_mock\\.go$"
`), Version: "v9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "# Сгенерировано platform-ci arch-config v9.9.9 из .go-arch-lint.platform.yml и .go-arch-lint.local.yml. Не редактировать.\n") {
		t.Fatalf("заголовок: %q", strings.SplitN(string(out), "\n", 2)[0])
	}
	c := decode(t, out)
	if c.Version != 3 || c.Components["report"].In != "internal/report" || c.Components["app"].In != "internal/app" {
		t.Fatalf("components: %+v", c.Components)
	}
	if got := strings.Join(c.Deps["app"].MayDependOn, ","); got != "domain,report" {
		t.Fatalf("deps.app.mayDependOn = %s", got)
	}
	if len(c.ExcludeFiles) != 2 {
		t.Fatalf("excludeFiles: %v", c.ExcludeFiles)
	}
}

func TestBuildNoLocal(t *testing.T) {
	out, err := Build(Options{Platform: []byte(platform), Version: "v9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.SplitN(string(out), "\n", 2)[0], "из .go-arch-lint.platform.yml.") {
		t.Fatalf("заголовок: %q", strings.SplitN(string(out), "\n", 2)[0])
	}
	if c := decode(t, out); len(c.Components) != 3 {
		t.Fatalf("components: %+v", c.Components)
	}
}

// Компонент или вендор с именем из файла платформы — конфликт: автор не переопределяет, где лежит компонент платформы.
func TestBuildConflict(t *testing.T) {
	for _, local := range []string{
		"components:\n  app: { in: internal/other }\n",
		"vendors:\n  v: { in: example.com/v }\n",
	} {
		pl := platform + "vendors:\n  v: { in: example.com/x }\n"
		_, err := Build(Options{Platform: []byte(pl), Local: []byte(local)})
		if !errors.Is(err, ErrInput) {
			t.Fatalf("%q: err = %v", local, err)
		}
		for _, s := range []string{".go-arch-lint.platform.yml", ".go-arch-lint.local.yml"} {
			if !strings.Contains(err.Error(), s) {
				t.Fatalf("в ошибке нет %q: %v", s, err)
			}
		}
	}
}

// Скаляр автора перекрывает скаляр платформы (workdir, allow.*), кроме version: версия схемы — у платформы.
func TestBuildScalars(t *testing.T) {
	out, err := Build(Options{Platform: []byte(platform), Local: []byte("allow:\n  depOnAnyVendor: true\n")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "depOnAnyVendor: true") {
		t.Fatalf("скаляр автора не применён:\n%s", out)
	}
	_, err = Build(Options{Platform: []byte(platform), Local: []byte("version: 2\n")})
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "version") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildBadInput(t *testing.T) {
	for _, o := range []Options{
		{Platform: []byte("components: [\n")},
		{Platform: []byte(platform), Local: []byte("- x\n")},
		{Platform: []byte("")},
	} {
		if _, err := Build(o); !errors.Is(err, ErrInput) {
			t.Fatalf("%q/%q: err = %v", o.Platform, o.Local, err)
		}
	}
}

// null (в том числе пустое значение) в слое заменил бы раздел платформы целиком — ошибка с путём ключа.
func TestBuildNull(t *testing.T) {
	for _, o := range []Options{
		{Platform: []byte(platform), Local: []byte("deps:\n")},
		{Platform: []byte(platform), Local: []byte("components:\n  report: ~\n")},
		{Platform: []byte(platform + "vendors:\n")},
	} {
		_, err := Build(o)
		if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "null") {
			t.Fatalf("%q/%q: err = %v", o.Platform, o.Local, err)
		}
	}
}
