package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTestReport(t *testing.T) {
	d := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	gm := write("go.mod", "module example.com/m\n")
	cov := write("coverage.out", "mode: set\nexample.com/m/a/a.go:1.1,2.2 2 1\nexample.com/m/a/a.go:3.1,4.2 2 0\n")
	ju := write("junit.xml", `<testsuites tests="2" failures="1" errors="0"></testsuites>`)
	sum := filepath.Join(d, "out", "summary", "test.md")
	cob := filepath.Join(d, "out", "coverage.xml")

	code, stdout, stderr := run(t, nil, "test-report", "--junit", ju, "--coverage", cov, "--cobertura", cob,
		"--summary", sum, "--exit-code", "1", "--go-mod", gm, "--prefix", "sub/", "--title", "test, Go 1.27.5")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "total:\t(statements)\t50.0%") {
		t.Fatalf("нет строки total: %q", stdout)
	}
	s, _ := os.ReadFile(sum)
	if !strings.Contains(string(s), "failure (код 1)") || !strings.Contains(string(s), "упало: 1") {
		t.Fatalf("сводка: %s", s)
	}
	c, _ := os.ReadFile(cob)
	if !strings.Contains(string(c), `filename="sub/a/a.go"`) {
		t.Fatalf("Cobertura: %s", c)
	}

	// Тесты не запускались: ни JUnit, ни профиля — сводка всё равно пишется.
	sum2 := filepath.Join(d, "s2.md")
	code, _, stderr = run(t, nil, "test-report", "--junit", filepath.Join(d, "none.xml"), "--coverage", filepath.Join(d, "none.out"),
		"--summary", sum2, "--exit-code", "2", "--prefix", "")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	s, _ = os.ReadFile(sum2)
	if !strings.Contains(string(s), "Отчёта JUnit нет") {
		t.Fatalf("сводка: %s", s)
	}

	// Битый JUnit — ошибка, видна в stderr и аннотацией на GitHub.
	bad := write("bad.xml", "<testsuites")
	code, stdout, stderr = run(t, map[string]string{"GITHUB_ACTIONS": "true"}, "test-report", "--junit", bad, "--summary", sum2)
	if code != 2 || !strings.Contains(stderr, "test-report: ") || !strings.Contains(stdout, "::error title=test-report::") {
		t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, _ := run(t, nil, "test-report", "--junit", ju); code != 2 {
		t.Fatalf("без --summary: код %d", code)
	}
}
