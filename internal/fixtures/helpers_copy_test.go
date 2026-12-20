//go:build integration || renovate

package fixtures

// Хелперы копий фикстур и проверок исхода команд (теги integration и renovate).

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// parallel запускает тест фикстур верхнего уровня параллельно с остальными и даёт его командам свой
// TMPDIR. golangci-lint берёт блокировку $TMPDIR/golangci-lint.lock и через 5 с ожидания падает
// («parallel golangci-lint is running»), поэтому у каждого теста она своя. t.Setenv с t.Parallel
// несовместим, поэтому окружение передаёт run (cmd.Env), в том числе подтестам.
func parallel(t *testing.T) {
	t.Helper()
	t.Parallel()
	parallelEnv.Store(t.Name(), []string{"TMPDIR=" + t.TempDir()})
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
// на абсолютный путь taskfiles/ рабочей копии. .bin не копируется: инструменты берутся из общего каталога toolsDir.
func makeCopy(t *testing.T, name string) string {
	t.Helper()
	root := repoRoot(t)
	src := filepath.Join(root, "tests", name)
	dst := t.TempDir()
	skip := map[string]bool{".golangci.yml": true}
	// Собранный arch-config .go-arch-lint.yml (есть файл платформы) — результат задачи, а не исходник фикстуры.
	if fileExists(filepath.Join(src, ".go-arch-lint.platform.yml")) {
		skip[".go-arch-lint.yml"] = true
	}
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
	tf, err := os.ReadFile(filepath.Join(src, "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	tf = bytes.ReplaceAll(tf, []byte("../../taskfiles/"), []byte(filepath.Join(root, "taskfiles")+"/"))
	writeFile(t, filepath.Join(dst, "Taskfile.yml"), string(tf))
	// Модуль examples/ фикстуры подключает общий Taskfile на уровень глубже.
	if ex := filepath.Join(dst, "examples", "Taskfile.yml"); fileExists(ex) {
		tf := strings.ReplaceAll(readFile(t, ex), "../../../taskfiles/", filepath.Join(root, "taskfiles")+"/")
		writeFile(t, ex, tf)
	}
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
