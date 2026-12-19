//go:build integration || renovate || release

package fixtures

// Хелперы, общие для всех тегов пакета: корень репозитория и запуск команд. Хелперы копий
// фикстур — в helpers_copy_test.go (без тега release, где они не нужны).

import (
	"bytes"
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

// toolsDir — <корень ci>/.bin/tools (в .gitignore): общий для процесса и для повторных локальных
// запусков, поэтому тёплый прогон не скачивает инструменты заново.
func toolsDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), ".bin", "tools")
}

// parallelEnv — окружение команд теста верхнего уровня, запущенного через parallel (ключ — имя теста).
var parallelEnv sync.Map

// run выполняет команду в dir и возвращает объединённый вывод и ошибку.
func run(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	// Окружение CI раннера сбрасывается: задачи фикстур ведут себя как локальный запуск (cienv: local),
	// иначе на GitHub меняются версия и репозиторий образа и база proto-breaking.
	// Инструменты platform-ci tool — в одном каталоге на все копии фикстур (скачиваются один раз,
	// установка атомарна и безопасна при параллельных тестах); env теста может его заменить.
	base := []string{"GOTOOLCHAIN=local", "GITHUB_ACTIONS=", "GITLAB_CI=", "PLATFORM_CI_TOOLS_DIR=" + toolsDir(t)}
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
