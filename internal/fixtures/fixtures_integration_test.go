//go:build integration

package fixtures

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const (
	headerPrefix = "# Сгенерировано platform-ci lint-config "
	profileNull  = "linters:\n  settings:\n    depguard:\n      rules:\n        hygiene: null\n        golden-grpc: null\n"
	mathRandGo   = "package greet\n\nimport \"math/rand\"\n\n// Source — тип из math/rand: импорт запрещён правилом hygiene.\ntype Source = rand.Source\n"
	allProfile   = "hygiene golden-di golden-config golden-grpc golden-logging"
)

// depguardRules — имена правил linters.settings.depguard.rules в .golangci.yml.
func depguardRules(cfg string) []string {
	var c struct {
		Linters struct {
			Settings struct {
				Depguard struct {
					Rules map[string]any
				}
			}
		}
	}
	if err := yaml.Unmarshal([]byte(cfg), &c); err != nil {
		return []string{"<ошибка YAML: " + err.Error() + ">"}
	}
	var out []string
	for k := range c.Linters.Settings.Depguard.Rules {
		out = append(out, k)
	}
	return out
}

func hasAll(have []string, want ...string) bool {
	set := map[string]bool{}
	for _, h := range have {
		set[h] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestFixtureLibrary(t *testing.T) {
	root := repoRoot(t)
	fixture := filepath.Join(root, "tests", "go-library")
	t.Cleanup(func() {
		for _, f := range []string{"report.xml", "coverage.out", ".golangci.yml"} {
			_ = os.Remove(filepath.Join(fixture, f))
		}
	})

	t.Run("test: код 0, report.xml, coverage.out, total", func(t *testing.T) {
		out, err := task(t, fixture, "test")
		expect(t, true, out, err)
		if !fileExists(filepath.Join(fixture, "report.xml")) || !fileExists(filepath.Join(fixture, "coverage.out")) ||
			!regexp.MustCompile(`total:\s+\(statements\)\s+[0-9.]+%`).MatchString(out) {
			t.Fatalf("нет report.xml, coverage.out или строки total:\n%s", tail(out, 20))
		}
	})

	t.Run("test не запускает интеграционный тест", func(t *testing.T) {
		report := readFile(t, filepath.Join(fixture, "report.xml"))
		if !strings.Contains(report, "TestHello") {
			t.Fatal("report.xml не содержит обычных тестов, проверка бессмысленна")
		}
		if strings.Contains(report, "TestIntegrationBusyboxRuns") {
			t.Fatal("test запустил интеграционный тест")
		}
	})

	t.Run("test-integration: код 0, интеграционный тест выполнен", func(t *testing.T) {
		// Тест существует только под тегом integration, поэтому код 0 означает, что он выполнен.
		listed, _ := run(t, fixture, nil, "go", "test", "-tags", "integration", "-list", "Integration", "./...")
		out, err := task(t, fixture, "test-integration")
		expect(t, true, out, err)
		if !strings.Contains(listed, "TestIntegrationBusyboxRuns") {
			t.Fatalf("интеграционный тест не найден:\n%s", listed)
		}
	})

	good := makeCopy(t, "go-library")
	t.Run("tidy-check на чистой копии", func(t *testing.T) {
		out, err := task(t, good, "tidy-check")
		expect(t, true, out, err)
	})
	t.Run("generate-check на чистой копии", func(t *testing.T) {
		out, err := task(t, good, "generate-check")
		expect(t, true, out, err)
	})
	t.Run("has-integration печатает true на фикстуре", func(t *testing.T) {
		out, err := task(t, good, "has-integration")
		if err != nil || strings.TrimSpace(out) != "true" {
			t.Fatalf("err=%v, вывод %q", err, out)
		}
	})
	t.Run("has-integration печатает false без интеграционных тестов", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		_ = filepath.WalkDir(c, func(p string, d os.DirEntry, _ error) error {
			if strings.HasSuffix(p, "_integration_test.go") {
				_ = os.Remove(p)
			}
			return nil
		})
		out, err := task(t, c, "has-integration")
		if err != nil || strings.TrimSpace(out) != "false" {
			t.Fatalf("err=%v, вывод %q", err, out)
		}
	})
	t.Run("tidy-check падает на лишнем require", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "go.mod"), readFile(t, filepath.Join(c, "go.mod"))+"\nrequire example.com/unused v1.0.0\n")
		out, err := task(t, c, "tidy-check")
		expect(t, false, out, err)
	})
	t.Run("generate-check падает на испорченном файле", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		p := filepath.Join(c, "greet", "greet_gen.go")
		writeFile(t, p, readFile(t, p)+"// порча\n")
		gitCommit(t, c, "corrupt")
		out, err := task(t, c, "generate-check")
		expect(t, false, out, err)
	})
	t.Run("generate-check падает на новом неотслеживаемом файле", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		if err := os.Remove(filepath.Join(c, "greet", "greet_gen.go")); err != nil {
			t.Fatal(err)
		}
		gitCommit(t, c, "rm")
		out, err := task(t, c, "generate-check")
		expect(t, false, out, err)
	})

	t.Run("lint на фикстуре: код 0", func(t *testing.T) {
		out, err := task(t, fixture, "lint")
		expect(t, true, out, err)
	})
	t.Run(".golangci.yml: заголовок platform-ci, правила hygiene, golden-* и из .golangci.local.yml", func(t *testing.T) {
		cfg := readFile(t, filepath.Join(fixture, ".golangci.yml"))
		if !strings.HasPrefix(cfg, headerPrefix) {
			t.Fatalf("заголовок: %q", strings.SplitN(cfg, "\n", 2)[0])
		}
		rules := depguardRules(cfg)
		if !hasAll(rules, append(strings.Fields(allProfile), "local-greet-no-http")...) {
			t.Fatalf("правила: %v", rules)
		}
	})
	t.Run("lint без сети после установки (GOPROXY=off)", func(t *testing.T) {
		out, err := run(t, fixture, []string{"GOPROXY=off"}, "task", "-d", fixture, "lint")
		expect(t, true, out, err)
	})
	t.Run("lint падает на net/http в greet (depguard)", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "status.go"),
			"package greet\n\nimport \"net/http\"\n\n// StatusOK — код успешного ответа.\nconst StatusOK = http.StatusOK\n")
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "depguard") {
			t.Fatalf("depguard в выводе не найден:\n%s", tail(out, 20))
		}
	})
	t.Run("без .golangci.local.yml: только правила эталона", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		if err := os.Remove(filepath.Join(c, ".golangci.local.yml")); err != nil {
			t.Fatal(err)
		}
		out, err := task(t, c, "lint")
		expect(t, true, out, err)
		cfg := readFile(t, filepath.Join(c, ".golangci.yml"))
		want := filepath.Join(t.TempDir(), "want.yml")
		if o, err := run(t, c, nil, ".bin/platform-ci", "lint-config", "--local", filepath.Join(c, "missing.yml"), "--out", want); err != nil {
			t.Fatalf("lint-config: %v\n%s", err, o)
		}
		if cfg != readFile(t, want) {
			t.Fatal(".golangci.yml без локальной части отличается от lint-config без локальной части")
		}
		if rules := depguardRules(cfg); len(rules) != 5 || !hasAll(rules, strings.Fields(allProfile)...) {
			t.Fatalf("правила: %v", rules)
		}
	})
	t.Run("модуль платформы не может отключить правило через null", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, ".golangci.local.yml"), profileNull)
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "lint-config: модуль платформы") {
			t.Fatalf("нет ошибки lint-config про модуль платформы:\n%s", tail(out, 20))
		}
	})
}

func TestFixtureService(t *testing.T) {
	root := repoRoot(t)
	service := filepath.Join(root, "tests", "go-service")
	t.Cleanup(func() {
		for _, f := range []string{"report.xml", "coverage.out", ".golangci.yml"} {
			_ = os.Remove(filepath.Join(service, f))
		}
	})
	for _, name := range []string{"arch-lint", "proto-lint", "test", "lint"} {
		t.Run("service: "+name, func(t *testing.T) {
			out, err := task(t, service, name)
			expect(t, true, out, err)
		})
	}
	t.Run("service: lint, arch-lint и platform-upgrade параллельно", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		out, err := task(t, c, "--parallel", "lint", "arch-lint", "platform-upgrade")
		expect(t, true, out, err)
		if !strings.Contains(out, "current=") {
			t.Fatalf("platform-upgrade не напечатал current=:\n%s", tail(out, 20))
		}
		if v, err := run(t, c, nil, ".bin/platform-ci", "version"); err != nil {
			t.Fatalf(".bin/platform-ci повреждён: %v\n%s", err, v)
		}
	})
	t.Run("service вне платформы: null отключает hygiene, lint проходит с math/rand", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		writeFile(t, filepath.Join(c, "internal", "domain", "rand.go"), strings.Replace(mathRandGo, "package greet", "package domain", 1))
		// Без null: hygiene запрещает math/rand.
		out, err := task(t, c, "lint", "PLATFORM_MODULE_PREFIX=example.invalid/")
		expect(t, false, out, err)
		if !strings.Contains(out, "depguard") {
			t.Fatalf("depguard в выводе не найден:\n%s", tail(out, 20))
		}
		writeFile(t, filepath.Join(c, ".golangci.local.yml"), profileNull)
		out, err = task(t, c, "lint", "PLATFORM_MODULE_PREFIX=example.invalid/")
		expect(t, true, out, err)
		if !strings.Contains(out, "lint-config: отключены правила профиля: golden-grpc, hygiene") {
			t.Fatalf("нет списка отключённых правил:\n%s", tail(out, 20))
		}
		cfg := readFile(t, filepath.Join(c, ".golangci.yml"))
		if rules := depguardRules(cfg); hasAll(rules, "hygiene") || hasAll(rules, "golden-grpc") || !hasAll(rules, "golden-di") {
			t.Fatalf("правила: %v", rules)
		}
	})
	t.Run("service: arch-lint падает, если domain импортирует app", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		writeFile(t, filepath.Join(c, "internal", "domain", "bad.go"),
			"package domain\n\nimport \"github.com/a1exv1/go-platform-ci/tests/go-service/internal/app\"\n\n// Bad нарушает правило: domain не зависит от app.\nvar Bad = app.Describe\n")
		out, err := task(t, c, "arch-lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "internal/domain/bad.go:3") {
			t.Fatalf("нарушения в выводе нет:\n%s", tail(out, 20))
		}
	})
	proto := filepath.Join("api", "proto", "fixture", "v1", "fixture.proto")
	t.Run("service: proto-lint падает на proto без package", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		p := filepath.Join(c, proto)
		writeFile(t, p, regexp.MustCompile(`(?m)^package .*\n`).ReplaceAllString(readFile(t, p), ""))
		out, err := task(t, c, "proto-lint")
		expect(t, false, out, err)
	})
	t.Run("service: proto-breaking", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		if out, err := run(t, c, nil, "git", "branch", "-M", "main"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		out, err := task(t, c, "proto-breaking")
		expect(t, true, out, err)
		p := filepath.Join(c, proto)
		writeFile(t, p, regexp.MustCompile(`(?m)^  string message = 1;\n`).ReplaceAllString(readFile(t, p), ""))
		out, err = task(t, c, "proto-breaking")
		expect(t, false, out, err)
	})

	var lastImage string
	buildImage := func(t *testing.T, vars ...string) {
		t.Helper()
		c := makeCopy(t, "go-service")
		args := append([]string{
			"-d", c, "image", "PUSH=false", "VERSION=v9.9.9", "COMMIT=abc",
			"BUILDINFO_PACKAGE=github.com/a1exv1/go-platform-ci/tests/go-service/internal/buildinfo",
		}, vars...)
		out, err := run(t, c, nil, "task", args...)
		expect(t, true, out, err)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		img := strings.TrimSpace(lines[len(lines)-1])
		// ko добавляет и тег latest — его тоже убираем.
		t.Cleanup(func() {
			_, _ = run(t, c, nil, "docker", "rmi", "-f", img, img[:strings.LastIndex(img, ":")]+":latest")
		})
		// Только stdout: на arm64 Docker пишет в stderr предупреждение о платформе linux/amd64.
		b, err := exec.Command("docker", "run", "--rm", img).Output()
		got := string(b)
		if err != nil || strings.TrimSpace(got) != "version=v9.9.9 commit=abc" {
			t.Fatalf("образ %q напечатал %q (%v)", img, got, err)
		}
		lastImage = img
	}
	t.Run("image: MAIN_PACKAGE со слешем в конце", func(t *testing.T) {
		buildImage(t, "MAIN_PACKAGE=./cmd/fixture-service/")
	})
	t.Run("image: MAIN_PACKAGE по умолчанию, пользователь nonroot", func(t *testing.T) {
		buildImage(t)
		user, _ := run(t, root, nil, "docker", "inspect", "-f", "{{.Config.User}}", lastImage)
		user = strings.TrimSpace(user)
		if !regexp.MustCompile(`^(65532|nonroot)(:.*)?$`).MatchString(user) {
			t.Fatalf("пользователь %q, ожидался 65532/nonroot", user)
		}
	})
	t.Run("image: два каталога в cmd/ без MAIN_PACKAGE — ошибка с подсказкой", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		if err := os.MkdirAll(filepath.Join(c, "cmd", "other"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(c, "cmd", "other", "main.go"), readFile(t, filepath.Join(c, "cmd", "fixture-service", "main.go")))
		out, err := task(t, c, "image", "PUSH=false")
		expect(t, false, out, err)
		if !strings.Contains(out, "MAIN_PACKAGE") {
			t.Fatalf("подсказки про MAIN_PACKAGE нет:\n%s", tail(out, 20))
		}
	})
}
