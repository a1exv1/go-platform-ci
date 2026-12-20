package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lintReportFile(t *testing.T, n int) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"description":"errcheck: bad, 100%","check_name":"errcheck","location":{"path":"tests/m/a.go","lines":{"begin":` +
			string(rune('1'+i%9)) + `}}}`)
	}
	b.WriteString("]")
	d := t.TempDir()
	write(t, d, "cc.json", b.String())
	return filepath.Join(d, "cc.json")
}

func TestLintReportAnnotationsLimited(t *testing.T) {
	report := lintReportFile(t, 12)
	summary := filepath.Join(t.TempDir(), "summary", "lint.md")
	code, stdout, stderr := run(t, map[string]string{"GITHUB_ACTIONS": "true"},
		"lint-report", "--codeclimate", report, "--summary", summary, "--annotations", "10")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 11 {
		t.Fatalf("строк %d:\n%s", len(lines), stdout)
	}
	if lines[0] != "::error file=tests/m/a.go,line=1,title=errcheck::bad, 100%25" {
		t.Fatalf("аннотация %q", lines[0])
	}
	if lines[10] != "lint-report: ещё 2 замечаний без аннотаций — полный список в сводке задачи и в логе выше" {
		t.Fatalf("хвост %q", lines[10])
	}
	b, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	// Сводка полная: все 12.
	if !strings.Contains(string(b), "Замечаний: 12.") || strings.Count(string(b), "| `tests/m/a.go` |") != 12 {
		t.Fatalf("сводка:\n%s", b)
	}
}

func TestLintReportNoAnnotationsOutsideGitHub(t *testing.T) {
	report := lintReportFile(t, 2)
	for _, env := range []map[string]string{nil, {"GITLAB_CI": "true"}} {
		code, stdout, stderr := run(t, env, "lint-report", "--codeclimate", report, "--annotations", "10")
		if code != 0 || stdout != "" {
			t.Fatalf("код %d, stdout %q, stderr %q", code, stdout, stderr)
		}
	}
	// --annotations 0 на GitHub — тоже без аннотаций (публичный репозиторий: замечания в code scanning).
	if code, stdout, _ := run(t, map[string]string{"GITHUB_ACTIONS": "true"}, "lint-report", "--codeclimate", report); code != 0 || stdout != "" {
		t.Fatalf("код %d, stdout %q", code, stdout)
	}
}

func TestLintReportMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.json")
	summary := filepath.Join(t.TempDir(), "lint.md")
	// Линтер упал до отчёта: сводка с причиной, код 0 (код задачи даёт сам линтер).
	code, _, stderr := run(t, nil, "lint-report", "--codeclimate", missing, "--summary", summary, "--exit-code", "3")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	if b, _ := os.ReadFile(summary); !strings.Contains(string(b), "завершился с кодом 3 до отчёта") {
		t.Fatalf("сводка %q", b)
	}
	// Линтер успешен, а отчёта нет — ошибка.
	if code, _, _ := run(t, nil, "lint-report", "--codeclimate", missing); code != 2 {
		t.Fatalf("код %d", code)
	}
	if code, _, _ := run(t, nil, "lint-report", "--annotations", "-1"); code != 2 {
		t.Fatalf("код %d", code)
	}
}

// Точные сводка и аннотация на реальном замечании gosec из живой проверки (lintprobe.go:7).
func TestLintReportExactGosec(t *testing.T) {
	d := t.TempDir()
	write(t, d, "cc.json", `[{"description":"gosec: G104: Errors unhandled","check_name":"gosec","severity":"major",`+
		`"fingerprint":"F","location":{"path":"internal/app/lintprobe.go","lines":{"begin":7}}}]`)
	summary := filepath.Join(d, "lint.md")
	code, stdout, stderr := run(t, map[string]string{"GITHUB_ACTIONS": "true"},
		"lint-report", "--codeclimate", filepath.Join(d, "cc.json"), "--summary", summary, "--annotations", "10")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	if want := "::error file=internal/app/lintprobe.go,line=7,title=gosec::G104: Errors unhandled\n"; stdout != want {
		t.Fatalf("аннотации %q, ожидалось %q", stdout, want)
	}
	b, _ := os.ReadFile(summary)
	want := "## lint\n\nЗамечаний: 1.\n\n| Файл | Строка | Линтер | Замечание |\n|---|---|---|---|\n" +
		"| `internal/app/lintprobe.go` | 7 | gosec | G104: Errors unhandled |\n"
	if string(b) != want {
		t.Fatalf("сводка %q\nожидалось %q", b, want)
	}
}

func TestLintReportExactClean(t *testing.T) {
	d := t.TempDir()
	write(t, d, "cc.json", "[]")
	summary := filepath.Join(d, "lint.md")
	code, stdout, _ := run(t, map[string]string{"GITHUB_ACTIONS": "true"},
		"lint-report", "--codeclimate", filepath.Join(d, "cc.json"), "--summary", summary, "--annotations", "10")
	b, _ := os.ReadFile(summary)
	if code != 0 || stdout != "" || string(b) != "## lint\n\nЗамечаний нет.\n" {
		t.Fatalf("код %d, stdout %q, сводка %q", code, stdout, b)
	}
}
