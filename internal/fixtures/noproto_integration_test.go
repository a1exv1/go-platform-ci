//go:build integration

package fixtures

import (
	"path/filepath"
	"strings"
	"testing"
)

const noprotoModule = "github.com/a1exv1/go-platform-ci/tests/go-service-noproto"

// TestFixtureServiceNoProto — сервис без proto, собранный как генератор шаблона: файлы платформы
// (.golangci.platform.yml, .platform-tools.platform.yaml, .go-arch-lint.platform.yml) и файлы автора
// поверх них, без buf.yaml и .proto, .go-arch-lint.yml не коммитится.
func TestFixtureServiceNoProto(t *testing.T) {
	parallel(t)
	t.Run("все задачи CI сервиса зелёные, generate-check чист после arch-lint и lint", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		if out, err := run(t, c, nil, "git", "branch", "-M", "main"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, name := range []string{"proto-lint", "proto-breaking", "arch-lint", "lint", "test", "tidy-check", "generate-check"} {
			out, err := task(t, c, name)
			expect(t, true, out, err)
			if name == "proto-lint" && !strings.Contains(out, "proto-lint: нет .proto и buf.yaml — сервис без proto, проверка пропущена") {
				t.Fatalf("нет строки пропуска:\n%s", tail(out, 10))
			}
		}
		cfg := readFile(t, filepath.Join(c, ".golangci.yml"))
		if rules := depguardRules(cfg); !hasAll(rules, "hygiene", "platform-domain-no-http", "local-report-no-sql") {
			t.Fatalf("правила: %v", rules)
		}
		arch := readFile(t, filepath.Join(c, ".go-arch-lint.yml"))
		if !strings.HasPrefix(arch, "# Сгенерировано platform-ci arch-config") || !strings.Contains(arch, "report:") {
			t.Fatalf(".go-arch-lint.yml:\n%s", arch)
		}
	})
	t.Run("proto-lint: buf.yaml без .proto — ошибка конфигурации", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, "buf.yaml"), readFile(t, filepath.Join(repoRoot(t), "tests", "go-service", "buf.yaml")))
		out, err := task(t, c, "proto-lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "есть buf.yaml, но нет ни одного .proto") {
			t.Fatalf("нет подсказки:\n%s", tail(out, 10))
		}
	})
	t.Run("proto-lint: новый .proto без buf.yaml — buf lint, нарушение правил красное", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		// Не добавлен в git: новый неигнорируемый файл тоже включает проверку.
		writeFile(t, filepath.Join(c, "api", "x.proto"), "syntax = \"proto3\";\n\nmessage x {}\n")
		out, err := task(t, c, "proto-lint")
		expect(t, false, out, err)
	})

	t.Run("lint: правило файла платформы срабатывает", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, "internal", "domain", "http.go"),
			"package domain\n\nimport \"net/http\"\n\n// Header — тип из net/http.\ntype Header = http.Header\n")
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "platform-domain-no-http") {
			t.Fatalf("нет находки правила платформы:\n%s", tail(out, 20))
		}
	})
	t.Run("lint: правило файла автора срабатывает", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, "internal", "report", "sql.go"),
			"package report\n\nimport \"database/sql\"\n\n// DB — тип из database/sql.\ntype DB = sql.DB\n")
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "local-report-no-sql") {
			t.Fatalf("нет находки правила автора:\n%s", tail(out, 20))
		}
	})
	t.Run("lint-config: одно имя правила у платформы и автора — понятная ошибка", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		p := filepath.Join(c, ".golangci.local.yml")
		writeFile(t, p, strings.Replace(readFile(t, p), "local-report-no-sql", "platform-domain-no-http", 1))
		out, err := task(t, c, "lint-config")
		expect(t, false, out, err)
		if !strings.Contains(out, "правило depguard platform-domain-no-http задано и в .golangci.platform.yml, и в .golangci.local.yml") {
			t.Fatalf("нет понятной ошибки:\n%s", tail(out, 10))
		}
	})

	t.Run("arch-lint: правило файла платформы срабатывает", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, "internal", "domain", "bad.go"),
			"package domain\n\nimport \""+noprotoModule+"/internal/app\"\n\n// Bad нарушает правило платформы: domain не зависит от app.\nvar Bad = app.Describe\n")
		out, err := task(t, c, "arch-lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "internal/domain/bad.go:3") {
			t.Fatalf("нарушения нет:\n%s", tail(out, 20))
		}
	})
	t.Run("arch-lint: правило файла автора срабатывает", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, "internal", "report", "bad.go"),
			"package report\n\nimport \""+noprotoModule+"/internal/app\"\n\n// Bad нарушает правило автора: report зависит только от domain.\nvar Bad = app.Describe\n")
		out, err := task(t, c, "arch-lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "internal/report/bad.go:3") {
			t.Fatalf("нарушения нет:\n%s", tail(out, 20))
		}
	})
	t.Run("arch-config: компонент платформы в файле автора — понятная ошибка", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		writeFile(t, filepath.Join(c, ".go-arch-lint.local.yml"), "components:\n  app: { in: internal/report }\n")
		out, err := task(t, c, "arch-lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "components app заданы и в .go-arch-lint.platform.yml, и в .go-arch-lint.local.yml") {
			t.Fatalf("нет понятной ошибки:\n%s", tail(out, 10))
		}
	})

	t.Run("tool: запись платформы доступна, запись автора перекрывает, повтор имени — ошибка", func(t *testing.T) {
		c := makeCopy(t, "go-service-noproto")
		out, err := task(t, c, "ci-install")
		expect(t, true, out, err)
		out, err = run(t, c, nil, ".bin/platform-ci", "tool", "list")
		expect(t, true, out, err)
		src := map[string]string{}
		for _, l := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
			if f := strings.Fields(l); len(f) >= 3 {
				src[f[0]] = f[2]
			}
		}
		if src["stringer"] != "платформа" || src["actionlint"] != "дополнение" {
			t.Fatalf("источники: %v\n%s", src, out)
		}
		p := filepath.Join(c, ".platform-tools.platform.yaml")
		writeFile(t, p, readFile(t, p)+"  - name: stringer\n    version: v0.54.0\n    go_package: golang.org/x/tools/cmd/stringer\n")
		out, err = run(t, c, nil, ".bin/platform-ci", "tool", "list")
		expect(t, false, out, err)
		if !strings.Contains(out, `.platform-tools.platform.yaml: имя "stringer" повторяется`) {
			t.Fatalf("нет понятной ошибки:\n%s", out)
		}
	})
}

// Сервис без генератора: .go-arch-lint.yml отслеживается, эталон .gitignore со строкой .go-arch-lint.yml
// его не скрывает — правка видна в git, arch-lint и generate-check проходят.
func TestFixtureArchLintTrackedWithGitignore(t *testing.T) {
	parallel(t)
	c := makeCopy(t, "go-service")
	writeFile(t, filepath.Join(c, ".gitignore"), readFile(t, filepath.Join(repoRoot(t), "tests", "go-service-noproto", ".gitignore")))
	gitCommit(t, c, "эталон .gitignore")
	if out, err := run(t, c, nil, "git", "ls-files", "--error-unmatch", ".go-arch-lint.yml"); err != nil {
		t.Fatalf(".go-arch-lint.yml не отслеживается: %v\n%s", err, out)
	}
	for _, name := range []string{"arch-lint", "generate-check"} {
		out, err := task(t, c, name)
		expect(t, true, out, err)
	}
	p := filepath.Join(c, ".go-arch-lint.yml")
	writeFile(t, p, readFile(t, p)+"# правка\n")
	out, err := run(t, c, nil, "git", "status", "--porcelain")
	if err != nil || !strings.Contains(out, ".go-arch-lint.yml") {
		t.Fatalf("правка отслеживаемого .go-arch-lint.yml не видна: %v\n%s", err, out)
	}
}

// Общая задача generate и своя generate потребителя: без excludes Task отказывается
// («Found multiple tasks»), с excludes: [generate] generate-check вызывает задачу потребителя.
func TestFixtureGenerateLocalOverride(t *testing.T) {
	parallel(t)
	c := makeCopy(t, "go-library")
	p := filepath.Join(c, "Taskfile.yml")
	base := readFile(t, p)
	local := "\ntasks:\n  generate:\n    cmds:\n      - echo local-generate-ran\n"
	writeFile(t, p, base+local)
	gitCommit(t, c, "своя generate")
	out, err := task(t, c, "generate-check")
	expect(t, false, out, err)
	if !strings.Contains(out, "Found multiple tasks (generate)") {
		t.Fatalf("ожидалась ошибка Task о повторе задачи:\n%s", tail(out, 10))
	}
	writeFile(t, p, strings.Replace(base, "    flatten: true\n", "    flatten: true\n    excludes: [generate]\n", 1)+local)
	gitCommit(t, c, "excludes")
	out, err = task(t, c, "generate-check")
	expect(t, true, out, err)
	if !strings.Contains(out, "local-generate-ran") {
		t.Fatalf("generate-check не вызвал задачу потребителя:\n%s", tail(out, 10))
	}
}
