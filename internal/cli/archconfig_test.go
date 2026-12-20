package cli

import (
	"os"
	"strings"
	"testing"
)

const archPlatform = "version: 3\ncomponents:\n  app: { in: internal/app }\n  domain: { in: internal/domain }\ndeps:\n  app:\n    mayDependOn: [domain]\n"

// Есть файл платформы: собирается .go-arch-lint.yml (с файлом автора); повторный запуск перезаписывает свой результат.
func TestArchConfig(t *testing.T) {
	chdir(t, t.TempDir())
	write(t, ".", ".go-arch-lint.platform.yml", archPlatform)
	write(t, ".", ".go-arch-lint.local.yml", "components:\n  report: { in: internal/report }\n")
	for range 2 {
		if code, _, stderr := run(t, nil, "arch-config"); code != 0 {
			t.Fatalf("код %d %q", code, stderr)
		}
	}
	b, err := os.ReadFile(".go-arch-lint.yml")
	if err != nil || !strings.HasPrefix(string(b), "# Сгенерировано platform-ci arch-config") || !strings.Contains(string(b), "report:") {
		t.Fatalf("%v\n%s", err, b)
	}
	if info, _ := os.Stat(".go-arch-lint.yml"); info.Mode().Perm() != 0o644 {
		t.Fatalf("права %v", info.Mode().Perm())
	}
}

// Нет файла платформы: .go-arch-lint.yml сервиса без генератора не трогается.
func TestArchConfigNoPlatform(t *testing.T) {
	chdir(t, t.TempDir())
	write(t, ".", ".go-arch-lint.yml", "version: 3\n# свой\n")
	code, _, stderr := run(t, nil, "arch-config")
	if code != 0 || !strings.Contains(stderr, ".go-arch-lint.platform.yml") {
		t.Fatalf("код %d %q", code, stderr)
	}
	if b, _ := os.ReadFile(".go-arch-lint.yml"); string(b) != "version: 3\n# свой\n" {
		t.Fatalf("файл изменён: %q", b)
	}
}

func TestArchConfigErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"файл автора без файла платформы", map[string]string{".go-arch-lint.local.yml": "components: {}\n"}, ".go-arch-lint.local.yml"},
		{"конфликт имён компонентов", map[string]string{
			".go-arch-lint.platform.yml": archPlatform,
			".go-arch-lint.local.yml":    "components:\n  app: { in: x }\n",
		}, "app"},
		{"свой .go-arch-lint.yml не перезаписывается", map[string]string{
			".go-arch-lint.platform.yml": archPlatform,
			".go-arch-lint.yml":          "version: 3\n",
		}, "не собран arch-config"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			chdir(t, t.TempDir())
			for f, body := range tc.files {
				write(t, ".", f, body)
			}
			code, _, stderr := run(t, nil, "arch-config")
			if code != 2 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("код %d %q", code, stderr)
			}
		})
	}
}

// Собранный arch-config .go-arch-lint.yml без файла платформы — устаревший результат: ошибка, а не тихий запуск.
func TestArchConfigStaleGenerated(t *testing.T) {
	chdir(t, t.TempDir())
	write(t, ".", ".go-arch-lint.yml", archGenerated+" v0.7.0 из .go-arch-lint.platform.yml. Не редактировать.\nversion: 3\n")
	code, _, stderr := run(t, nil, "arch-config")
	if code != 2 || !strings.Contains(stderr, "собран arch-config") {
		t.Fatalf("код %d %q", code, stderr)
	}
}
