package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlatformUpgrade(t *testing.T) {
	d := t.TempDir()
	write(t, d, ".platform.yaml", "template: v0.1.0\n")
	f := filepath.Join(d, ".platform.yaml")
	if code, out, _ := run(t, nil, "platform-upgrade", "--file", f, "--latest", "v0.2.0"); code != 0 || strings.TrimSpace(out) != "current=v0.1.0 latest=v0.2.0 upgrade=true" {
		t.Fatalf("код %d, %q", code, out)
	}
	if code, out, _ := run(t, nil, "platform-upgrade", "--file", f, "--check"); code != 0 || strings.TrimSpace(out) != "current=v0.1.0" {
		t.Fatalf("режим проверки: код %d, %q", code, out)
	}
	if code, _, errOut := run(t, nil, "platform-upgrade", "--file", filepath.Join(d, "missing.yaml")); code != 2 || !strings.Contains(errOut, "не найден") {
		t.Fatalf("нет файла: код %d, %q", code, errOut)
	}
	if code, _, _ := run(t, nil, "platform-upgrade", "--file", f, "--latest", "v0.2"); code != 2 {
		t.Fatalf("неверная версия: код %d", code)
	}
	if code, _, _ := run(t, nil, "platform-upgrade", "--file", f, "a"); code != 2 {
		t.Fatalf("лишний аргумент: код %d", code)
	}
}

func TestPlatformUpgradeFromTags(t *testing.T) {
	d := t.TempDir()
	write(t, d, ".platform.yaml", "template: v0.1.0\n")
	f := filepath.Join(d, ".platform.yaml")
	envF := filepath.Join(d, "out", "platform-upgrade.env")
	sum := filepath.Join(d, "out", "summary", "platform-upgrade.md")
	args := []string{"platform-upgrade", "--file", f, "--template-url", "https://example.com/t.git", "--env", envF, "--summary", sum}

	g := &fakeGit{tags: map[string]string{"v0.1.0": "a", "v0.3.0": "b", "v0.10.0-rc1": "c", "vx": "d"}}
	stubGit(t, g)
	code, out, stderr := run(t, nil, args...)
	if code != 0 || strings.TrimSpace(out) != "current=v0.1.0 latest=v0.3.0 upgrade=true" {
		t.Fatalf("код %d, %q, %q", code, out, stderr)
	}
	if b, _ := os.ReadFile(envF); string(b) != "PLATFORM_CI_TEMPLATE_CURRENT=v0.1.0\nPLATFORM_CI_TEMPLATE_LATEST=v0.3.0\nPLATFORM_CI_TEMPLATE_UPGRADE=true\n" {
		t.Fatalf("env %q", b)
	}
	if b, _ := os.ReadFile(sum); !strings.Contains(string(b), "Доступен шаблон v0.3.0") {
		t.Fatalf("сводка %q", b)
	}
	if got := g.calls[0]; got[1] != "https://example.com/t.git" {
		t.Fatalf("адрес %q", got)
	}

	// Тегов нет — обновления нет, код 0.
	stubGit(t, &fakeGit{})
	code, out, _ = run(t, nil, args...)
	if code != 0 || strings.TrimSpace(out) != "current=v0.1.0 latest= upgrade=false" {
		t.Fatalf("без тегов: код %d, %q", code, out)
	}
	if b, _ := os.ReadFile(envF); !strings.Contains(string(b), "PLATFORM_CI_TEMPLATE_LATEST=\n") {
		t.Fatalf("env %q", b)
	}

	// Шаблон недоступен — ошибка, а не «обновления нет»; устаревших файлов не остаётся.
	stubGit(t, &fakeGit{err: errors.New("repository not found")})
	code, _, stderr = run(t, nil, args...)
	if code != 1 || !strings.Contains(stderr, "не удалось получить теги шаблона") {
		t.Fatalf("недоступен: код %d, %q", code, stderr)
	}
	if _, err := os.Stat(envF); err == nil {
		t.Fatal("остался platform-upgrade.env прошлого запуска")
	}
}
