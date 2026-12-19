package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type koCall struct {
	env  []string
	args []string
}

func stubTool(t *testing.T, out string, err error) *[]koCall {
	t.Helper()
	var calls []koCall
	old := runTool
	runTool = func(_ context.Context, env []string, stdout, _ io.Writer, name string, args ...string) ([]byte, error) {
		calls = append(calls, koCall{env, append([]string{name}, args...)})
		_, _ = io.WriteString(stdout, out)
		return []byte(out), err
	}
	t.Cleanup(func() { runTool = old })
	return &calls
}

func chdir(t *testing.T, d string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func TestImagePublish(t *testing.T) {
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "cmd", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	chdir(t, d)
	newFakeTools(t, false)
	digest := "sha256:" + strings.Repeat("c", 64)
	calls := stubTool(t, "building...\nghcr.io/o/r:main-abc0123@"+digest+"\n", nil)
	env := with(with(ghMain, "GITHUB_SHA", "abc0123456"), "GITHUB_REF_TYPE", "branch")
	code, stdout, stderr := run(t, env, "image", "--push")
	if code != 0 {
		t.Fatalf("код %d: %s %s", code, stdout, stderr)
	}
	c := (*calls)[0]
	// Команда ko — из toolset: проверенный бинарник версии манифеста.
	if c.args[0] != toolPath(t, "ko", "v0.19.2") || c.args[1] != "build" || slices.Contains(c.args, "--local") {
		t.Fatalf("args %q", c.args)
	}
	if !slices.Contains(c.env, "KO_DOCKER_REPO=ghcr.io/o/r") || !slices.Contains(c.env, "KO_CONFIG_PATH=.bin/ko.yaml") {
		t.Fatalf("env %q", c.env)
	}
	b, _ := os.ReadFile(filepath.Join(".ci-out", "image.env"))
	want := "PLATFORM_CI_IMAGE=ghcr.io/o/r@" + digest + "\nPLATFORM_CI_IMAGE_TAG=main-abc0123\nPLATFORM_CI_BUILD_VERSION=main-abc0123\nPLATFORM_CI_PUSHED=true\n"
	if string(b) != want {
		t.Fatalf("image.env %q\nwant %q", b, want)
	}
	if s, _ := os.ReadFile(filepath.Join(".ci-out", "summary", "image.md")); !strings.Contains(string(s), "опубликован") {
		t.Fatalf("сводка %q", s)
	}
}

func TestImageFailures(t *testing.T) {
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "cmd", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	chdir(t, d)
	newFakeTools(t, false)
	// Устаревший image.env прошлого запуска не должен пережить неудачную сборку.
	if err := os.MkdirAll(".ci-out", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(".ci-out", "image.env"), []byte("PLATFORM_CI_IMAGE=old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stubTool(t, "", errors.New("exit status 1"))
	if code, _, stderr := run(t, ghMain, "image", "--push"); code != 1 || !strings.Contains(stderr, "ko build не удался") {
		t.Fatalf("код %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(".ci-out", "image.env")); err == nil {
		t.Fatal("остался image.env прошлого запуска")
	}
	stubTool(t, "ghcr.io/o/r:tag\n", nil)
	if code, _, stderr := run(t, ghMain, "image", "--push"); code != 1 || !strings.Contains(stderr, "sha256") {
		t.Fatalf("публикация без digest: код %d %q", code, stderr)
	}
	// --ko-version убран в v0.5: версия ko — в манифесте toolset.
	if code, _, stderr := run(t, ghMain, "image", "--ko-version", "v0.19.2"); code != 2 || !strings.Contains(stderr, "ko-version") {
		t.Fatalf("--ko-version: код %d %q", code, stderr)
	}
	// ko не прошёл проверку хеша — код 1, ko build не запускается.
	calls := stubTool(t, "", nil)
	newFakeTools(t, true)
	if code, _, stderr := run(t, ghMain, "image", "--push"); code != 1 || !strings.Contains(stderr, "файл сумм ko") || len(*calls) != 0 {
		t.Fatalf("хеш: код %d %q, вызовы %v", code, stderr, *calls)
	}
	// Ошибка дополнения манифеста — код 2.
	if err := os.WriteFile(".platform-tools.yaml", []byte("tools: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(t, ghMain, "image", "--push"); code != 2 || !strings.Contains(stderr, ".platform-tools.yaml") || len(*calls) != 0 {
		t.Fatalf("дополнение: код %d %q", code, stderr)
	}
}
