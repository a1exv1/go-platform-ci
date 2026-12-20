package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintConfig(t *testing.T) {
	d := t.TempDir()
	write(t, d, "go.mod", "module example.com/svc\n\ngo 1.26\n")
	write(t, d, ".golangci.local.yml", "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n        hygiene: null\n")
	out := filepath.Join(d, ".golangci.yml")
	code, _, stderr := run(t, nil, "lint-config", "--go-mod", filepath.Join(d, "go.mod"),
		"--local", filepath.Join(d, ".golangci.local.yml"), "--out", out)
	if code != 0 {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "lint-config: отключены правила профиля: golden-grpc, hygiene") {
		t.Fatalf("stderr %q", stderr)
	}
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), "golden-di") || strings.Contains(string(b), "golden-grpc") {
		t.Fatalf("результат: %v\n%s", err, b)
	}
}

func TestLintConfigNoLocal(t *testing.T) {
	d := t.TempDir()
	write(t, d, "go.mod", "module example.com/svc\n")
	out := filepath.Join(d, ".golangci.yml")
	code, _, stderr := run(t, nil, "lint-config", "--go-mod", filepath.Join(d, "go.mod"),
		"--local", filepath.Join(d, ".golangci.local.yml"), "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("права %v, want 0644", info.Mode().Perm())
	}
}

func TestLintConfigErrors(t *testing.T) {
	d := t.TempDir()
	write(t, d, "nomod", "go 1.26\n")
	write(t, d, "go.mod", "module github.com/a1exv1/go-platform-core\n")
	write(t, d, "null.yml", "linters: null\n")
	write(t, d, "off.yml", "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n")
	out := filepath.Join(d, ".golangci.yml")
	tests := []struct {
		name string
		code int
		args []string
	}{
		{"нет go.mod", 2, []string{"--go-mod", filepath.Join(d, "missing.mod")}},
		{"go.mod без module", 2, []string{"--go-mod", filepath.Join(d, "nomod")}},
		{"null вне правил", 2, []string{"--go-mod", filepath.Join(d, "go.mod"), "--local", filepath.Join(d, "null.yml")}},
		{"модуль платформы отключает правило", 1, []string{"--go-mod", filepath.Join(d, "go.mod"), "--local", filepath.Join(d, "off.yml")}},
		{"лишний аргумент", 2, []string{"--go-mod", filepath.Join(d, "go.mod"), "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"lint-config", "--out", out}, tt.args...)
			if code, _, stderr := run(t, nil, args...); code != tt.code {
				t.Fatalf("код %d (want %d), stderr %q", code, tt.code, stderr)
			}
			if _, err := os.Stat(out); err == nil {
				t.Fatal("при ошибке .golangci.yml не должен появляться")
			}
		})
	}
}

// Файл платформы между эталоном и файлом автора; конфликт имён правил — код 2 и оба файла в сообщении.
func TestLintConfigPlatform(t *testing.T) {
	d := t.TempDir()
	write(t, d, "go.mod", "module example.com/svc\n")
	write(t, d, ".golangci.platform.yml", "linters:\n  settings:\n    depguard:\n      rules:\n        platform-p:\n          deny:\n            - pkg: example.com/p\n")
	write(t, d, ".golangci.local.yml", "linters:\n  settings:\n    depguard:\n      rules:\n        local-l:\n          deny:\n            - pkg: example.com/l\n")
	out := filepath.Join(d, ".golangci.yml")
	args := []string{
		"lint-config", "--go-mod", filepath.Join(d, "go.mod"), "--platform", filepath.Join(d, ".golangci.platform.yml"),
		"--local", filepath.Join(d, ".golangci.local.yml"), "--out", out,
	}
	if code, _, stderr := run(t, nil, args...); code != 0 {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), "platform-p:") || !strings.Contains(string(b), "local-l:") {
		t.Fatalf("результат: %v\n%s", err, b)
	}
	write(t, d, ".golangci.local.yml", "linters:\n  settings:\n    depguard:\n      rules:\n        platform-p:\n          deny:\n            - pkg: example.com/l\n")
	code, _, stderr := run(t, nil, args...)
	if code != 2 || !strings.Contains(stderr, "platform-p") || !strings.Contains(stderr, ".golangci.platform.yml") || !strings.Contains(stderr, ".golangci.local.yml") {
		t.Fatalf("код %d, stderr %q", code, stderr)
	}
}
