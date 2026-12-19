//go:build integration || renovate

package fixtures

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// repoRoot — корень репозитория ci (тесты запускаются из internal/fixtures).
func repoRoot(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// parallelEnv — окружение команд теста верхнего уровня, запущенного через parallel (ключ — имя теста).
var parallelEnv sync.Map

// parallel запускает тест фикстур верхнего уровня параллельно с остальными и даёт его командам свой
// TMPDIR. golangci-lint берёт блокировку $TMPDIR/golangci-lint.lock и через 5 с ожидания падает
// («parallel golangci-lint is running»), поэтому у каждого теста она своя. t.Setenv с t.Parallel
// несовместим, поэтому окружение передаёт run (cmd.Env), в том числе подтестам.
func parallel(t *testing.T) {
	t.Helper()
	t.Parallel()
	parallelEnv.Store(t.Name(), []string{"TMPDIR=" + t.TempDir()})
}

// run выполняет команду в dir и возвращает объединённый вывод и ошибку.
func run(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	// Окружение CI раннера сбрасывается: задачи фикстур ведут себя как локальный запуск (cienv: local),
	// иначе на GitHub меняются версия и репозиторий образа и база proto-breaking.
	base := []string{"GOTOOLCHAIN=local", "GITHUB_ACTIONS=", "GITLAB_CI="}
	top, _, _ := strings.Cut(t.Name(), "/")
	if v, ok := parallelEnv.Load(top); ok {
		base = append(base, v.([]string)...)
	}
	cmd.Env = append(os.Environ(), append(base, env...)...)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	err := cmd.Run()
	return b.String(), err
}

// task — task -d dir args...
func task(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return run(t, dir, nil, "task", append([]string{"-d", dir}, args...)...)
}

// tail — последние n строк вывода для сообщения об ошибке.
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// gitCommit фиксирует всё в репозитории dir.
func gitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg}} {
		if out, err := run(t, dir, nil, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// makeCopy — копия фикстуры tests/<name> во временном git-репозитории; include переписан
// на абсолютный путь taskfiles/ рабочей копии. .bin не копируется, кроме golangci-lint (экономия загрузки).
func makeCopy(t *testing.T, name string) string {
	t.Helper()
	root := repoRoot(t)
	src := filepath.Join(root, "tests", name)
	dst := t.TempDir()
	skip := map[string]bool{".golangci.yml": true}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == ".bin" || rel == ".ci-out" {
			return filepath.SkipDir
		}
		if skip[rel] {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(p, target)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Копия golangci-lint — только экономия загрузки: параллельный тест может ставить его в фикстуру
	// прямо сейчас. Недописанную копию lint-install заменит (проверка версии), не скопированную — поставит.
	if lint := filepath.Join(src, ".bin", "golangci-lint"); fileExists(lint) {
		if err := os.MkdirAll(filepath.Join(dst, ".bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := copyFile(lint, filepath.Join(dst, ".bin", "golangci-lint")); err != nil {
			t.Logf("golangci-lint не скопирован (поставит lint-install): %v", err)
			_ = os.Remove(filepath.Join(dst, ".bin", "golangci-lint"))
		}
	}
	tf, err := os.ReadFile(filepath.Join(src, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	tf = bytes.ReplaceAll(tf, []byte("../../taskfiles/"), []byte(filepath.Join(root, "taskfiles")+"/"))
	writeFile(t, filepath.Join(dst, "Taskfile.yml"), string(tf))
	if out, err := run(t, dst, nil, "git", "init", "-q"); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	gitCommit(t, dst, "init")
	return dst
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, info.Mode().Perm())
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// expect проверяет исход команды: ok — код 0, иначе — ненулевой.
func expect(t *testing.T, ok bool, out string, err error) {
	t.Helper()
	if (err == nil) != ok {
		want := "успех"
		if !ok {
			want = "ошибка"
		}
		t.Fatalf("ожидалась %s, получено err=%v\n%s", want, err, tail(out, 20))
	}
}

func lookPath(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// nestedCopy — копия фикстуры в подкаталоге rel нового git-репозитория (модуль не в корне, как
// фикстуры самого ci): проверка путей отчётов от корня репозитория.
func nestedCopy(t *testing.T, name, rel string) string {
	t.Helper()
	c := makeCopy(t, name)
	if err := os.RemoveAll(filepath.Join(c, ".git")); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	dst := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(c, dst); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, repo, nil, "git", "init", "-q"); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	gitCommit(t, repo, "init")
	return dst
}
