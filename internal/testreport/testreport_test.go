package testreport

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "перезаписать golden-файлы")

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseProfileMergesDuplicates(t *testing.T) {
	p, err := ParseProfile(readTestdata(t, "coverage.out"))
	if err != nil {
		t.Fatal(err)
	}
	// 7 операторов; покрыты 2 (a.go:3) + 1 (a.go:7, повтор со счётчиком 2) + 1 (b.go) = 4.
	c, total := p.Statements()
	if c != 4 || total != 7 {
		t.Fatalf("покрыто %d из %d, want 4 из 7", c, total)
	}
	if got := TotalLine(p.Percent()); got != "total:\t(statements)\t57.1%" {
		t.Fatalf("TotalLine = %q", got)
	}
}

func TestParseProfileErrors(t *testing.T) {
	for name, in := range map[string]string{
		"нет mode":       "example.com/m/a.go:1.1,2.2 1 1\n",
		"нет позиции":    "mode: set\nexample.com/m/a.go 1 1\n",
		"плохой счётчик": "mode: set\nexample.com/m/a.go:1.1,2.2 1 x\n",
		"плохая позиция": "mode: set\nexample.com/m/a.go:1,2.2 1 1\n",
	} {
		if _, err := ParseProfile([]byte(in)); err == nil {
			t.Errorf("%s: ошибки нет", name)
		}
	}
}

func TestCoberturaGolden(t *testing.T) {
	p, err := ParseProfile(readTestdata(t, "coverage.out"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Cobertura(p, "example.com/m", "tests/m/")
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "coverage.golden.xml")
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := readTestdata(t, "coverage.golden.xml")
	if string(got) != string(want) {
		t.Fatalf("Cobertura не совпал с %s (go test -update):\n%s", golden, got)
	}
	for _, f := range []string{`filename="tests/m/a/a.go"`, `filename="tests/m/a/b.go"`, `filename="tests/m/b/c.go"`} {
		if !strings.Contains(string(got), f) {
			t.Errorf("нет %s: пути должны быть от корня репозитория", f)
		}
	}
}

func TestCoberturaModuleAtRoot(t *testing.T) {
	p, _ := ParseProfile([]byte("mode: set\nexample.com/m/x.go:1.1,1.5 1 1\n"))
	got, _ := Cobertura(p, "example.com/m", "")
	if !strings.Contains(string(got), `filename="x.go"`) {
		t.Fatalf("путь без префикса: %s", got)
	}
}

func TestParseJUnit(t *testing.T) {
	c, err := ParseJUnit(readTestdata(t, "junit.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if c != (Counts{Tests: 5, Failures: 1, Errors: 0, Skipped: 1}) {
		t.Fatalf("%+v", c)
	}
	if _, err := ParseJUnit([]byte("<html/>")); err == nil {
		t.Fatal("не-JUnit принят")
	}
	if _, err := ParseJUnit([]byte("<testsuites")); err == nil {
		t.Fatal("битый XML принят")
	}
}

func TestSummary(t *testing.T) {
	cov := 80.0
	got := Summary("test, Go 1.27.5", 1, &Counts{Tests: 5, Failures: 1}, &cov)
	for _, want := range []string{"### test, Go 1.27.5: failure (код 1)", "Тесты: 5, упало: 1, ошибок: 0, пропущено: 0", "Покрытие: 80.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	got = Summary("test", 0, nil, nil)
	if !strings.Contains(got, "### test: success") || !strings.Contains(got, "Отчёта JUnit нет") || strings.Contains(got, "Покрытие") {
		t.Errorf("без отчётов:\n%s", got)
	}
}
