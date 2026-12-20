package cli

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// stubProtoFiles подменяет git ls-files: список .proto рабочего каталога.
func stubProtoFiles(t *testing.T, files string) {
	t.Helper()
	old := gitRun
	gitRun = func(_ context.Context, _ []string, args ...string) ([]byte, error) {
		if args[0] != "ls-files" {
			t.Fatalf("неожиданный git %q", args)
		}
		return []byte(files), nil
	}
	t.Cleanup(func() { gitRun = old })
}

// Сервис без proto (нет .proto и buf.yaml): пропуск с понятной строкой и уведомлением, buf не вызывается.
func TestProtoLintSkip(t *testing.T) {
	chdir(t, t.TempDir())
	stubProtoFiles(t, "")
	calls := stubTool(t, "", nil)
	code, stdout, stderr := run(t, ghMain, "proto-lint")
	if code != 0 || len(*calls) != 0 {
		t.Fatalf("код %d, вызовы %v, %q", code, *calls, stderr)
	}
	if !strings.Contains(stdout, "proto-lint: нет .proto и buf.yaml — сервис без proto, проверка пропущена") ||
		!strings.Contains(stdout, "::notice title=proto-lint::") {
		t.Fatalf("stdout %q", stdout)
	}
}

// buf.yaml без единого .proto — ошибка конфигурации, а не пропуск.
func TestProtoLintBufYAMLWithoutProto(t *testing.T) {
	chdir(t, t.TempDir())
	write(t, ".", "buf.yaml", "version: v2\n")
	stubProtoFiles(t, "")
	calls := stubTool(t, "", nil)
	code, _, stderr := run(t, nil, "proto-lint")
	if code != 1 || len(*calls) != 0 || !strings.Contains(stderr, "есть buf.yaml, но нет ни одного .proto") {
		t.Fatalf("код %d, вызовы %v, %q", code, *calls, stderr)
	}
}

// Есть .proto (с buf.yaml или без) — buf lint.
func TestProtoLintRunsBuf(t *testing.T) {
	for _, withBuf := range []bool{true, false} {
		chdir(t, t.TempDir())
		newFakeTools(t, false)
		if withBuf {
			write(t, ".", "buf.yaml", "version: v2\n")
		}
		write(t, ".", "a.proto", "syntax = \"proto3\";\n")
		stubProtoFiles(t, "a.proto\n")
		calls := stubTool(t, "", nil)
		if code, _, stderr := run(t, nil, "proto-lint"); code != 0 {
			t.Fatalf("код %d %s", code, stderr)
		}
		want := []string{toolPath(t, "buf", "v1.76.0"), "lint"}
		if len(*calls) != 1 || !slices.Equal((*calls)[0].args, want) {
			t.Fatalf("%v", *calls)
		}
	}
}

// .proto удалён с диска без git rm: в индексе он есть, но сервис уже без proto — пропуск.
func TestProtoLintDeletedFromDisk(t *testing.T) {
	chdir(t, t.TempDir())
	stubProtoFiles(t, "api/gone.proto\n")
	calls := stubTool(t, "", nil)
	code, stdout, _ := run(t, nil, "proto-lint")
	if code != 0 || len(*calls) != 0 || !strings.Contains(stdout, "проверка пропущена") {
		t.Fatalf("код %d, вызовы %v, %q", code, *calls, stdout)
	}
}
