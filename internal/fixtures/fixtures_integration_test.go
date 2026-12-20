//go:build integration

package fixtures

import (
	"crypto/sha256"
	"encoding/hex"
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
	parallel(t)
	root := repoRoot(t)
	fixture := filepath.Join(root, "tests", "go-library")
	t.Cleanup(func() {
		_ = os.RemoveAll(filepath.Join(fixture, ".ci-out"))
		_ = os.Remove(filepath.Join(fixture, ".golangci.yml"))
	})
	out := func(name string) string { return filepath.Join(fixture, ".ci-out", name) }

	t.Run("test: код 0, .ci-out (junit, coverage, Cobertura от корня репозитория, сводка), total", func(t *testing.T) {
		// Устаревший отчёт прошлого запуска задача удаляет перед запуском.
		if err := os.MkdirAll(filepath.Join(fixture, ".ci-out", "summary"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, out("junit.xml"), "stale")
		o, err := task(t, fixture, "test")
		expect(t, true, o, err)
		for _, f := range []string{"junit.xml", "coverage.out", "coverage.xml", "summary/test.md"} {
			if !fileExists(out(f)) {
				t.Fatalf("нет .ci-out/%s:\n%s", f, tail(o, 20))
			}
		}
		if !regexp.MustCompile(`total:\s+\(statements\)\s+[0-9.]+%`).MatchString(o) {
			t.Fatalf("нет строки total:\n%s", tail(o, 20))
		}
		if !strings.Contains(readFile(t, out("coverage.xml")), `filename="tests/go-library/greet/greet.go"`) {
			t.Fatal("пути Cobertura не от корня репозитория")
		}
		if s := readFile(t, out("summary/test.md")); !strings.Contains(s, ": success") || !strings.Contains(s, "Покрытие: ") {
			t.Fatalf("сводка:\n%s", s)
		}
	})

	t.Run("test не запускает интеграционный тест", func(t *testing.T) {
		report := readFile(t, out("junit.xml"))
		if !strings.Contains(report, "TestHello") {
			t.Fatal("junit.xml не содержит обычных тестов, проверка бессмысленна")
		}
		if strings.Contains(report, "TestIntegrationBusyboxRuns") {
			t.Fatal("test запустил интеграционный тест")
		}
	})

	t.Run("test падает на упавшем тесте, сводка и отчёты записаны", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "fail_test.go"), "package greet\n\nimport \"testing\"\n\nfunc TestFails(t *testing.T) { t.Fatal(\"boom\") }\n")
		o, err := task(t, c, "test")
		expect(t, false, o, err)
		s := readFile(t, filepath.Join(c, ".ci-out", "summary", "test.md"))
		if !strings.Contains(s, "failure") || !strings.Contains(s, "упало: 1") {
			t.Fatalf("сводка:\n%s", s)
		}
		if !fileExists(filepath.Join(c, ".ci-out", "coverage.xml")) {
			t.Fatal("нет coverage.xml при упавших тестах")
		}
	})

	t.Run("test: пакет не собирается — сводка без JUnit-счётчиков, код ≠ 0", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "broken.go"), "package greet\n\nfunc broken( {\n")
		o, err := task(t, c, "test")
		expect(t, false, o, err)
		if s := readFile(t, filepath.Join(c, ".ci-out", "summary", "test.md")); !strings.Contains(s, "failure") {
			t.Fatalf("сводка:\n%s", s)
		}
	})

	t.Run("test-integration: код 0, интеграционный тест выполнен", func(t *testing.T) {
		// Тест существует только под тегом integration, поэтому код 0 означает, что он выполнен.
		listed, _ := run(t, fixture, nil, "go", "test", "-tags", "integration", "-list", "Integration", "./...")
		o, err := task(t, fixture, "test-integration")
		expect(t, true, o, err)
		if !strings.Contains(listed, "TestIntegrationBusyboxRuns") {
			t.Fatalf("интеграционный тест не найден:\n%s", listed)
		}
		if !strings.Contains(readFile(t, out("junit-integration.xml")), "TestIntegrationBusyboxRuns") {
			t.Fatal("в junit-integration.xml нет интеграционного теста")
		}
		if !strings.Contains(readFile(t, out("summary/test-integration.md")), ": success") {
			t.Fatal("сводка test-integration")
		}
	})

	good := makeCopy(t, "go-library")
	t.Run("test-integration: TEST_INTEGRATION_TIMEOUT передаётся в go test -timeout", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		out, err := task(t, c, "test-integration", "TEST_INTEGRATION_TIMEOUT=1ms")
		expect(t, false, out, err)
		if !strings.Contains(out, "test timed out after 1ms") {
			t.Fatalf("нет срабатывания срока go test:\n%s", tail(out, 20))
		}
	})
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
		if env := readFile(t, filepath.Join(good, ".ci-out", "integration.env")); env != "PLATFORM_CI_HAS_INTEGRATION=true\n" {
			t.Fatalf("integration.env: %q", env)
		}
	})
	t.Run("has-integration печатает false без интеграционных тестов", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		_ = filepath.WalkDir(c, func(p string, _ os.DirEntry, _ error) error {
			if strings.HasSuffix(p, "_integration_test.go") {
				_ = os.Remove(p)
			}
			return nil
		})
		out, err := task(t, c, "has-integration")
		if err != nil || strings.TrimSpace(out) != "false" {
			t.Fatalf("err=%v, вывод %q", err, out)
		}
		if env := readFile(t, filepath.Join(c, ".ci-out", "integration.env")); env != "PLATFORM_CI_HAS_INTEGRATION=false\n" {
			t.Fatalf("integration.env: %q", env)
		}
		// test-integration без тестов: код 0 и сводка «пропущено», go не нужен.
		out, err = run(t, c, []string{"PATH=" + filepath.Dir(lookPath(t, "task")) + ":/usr/bin:/bin"}, "task", "-d", c, "test-integration")
		expect(t, true, out, err)
		if !strings.Contains(readFile(t, filepath.Join(c, ".ci-out", "summary", "test-integration.md")), "пропущено") {
			t.Fatal("нет сводки «пропущено»")
		}
	})
	t.Run("tidy-check падает на лишнем require, подсказка с каталогом модуля", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "go.mod"), readFile(t, filepath.Join(c, "go.mod"))+"\nrequire example.com/unused v1.0.0\n")
		out, err := task(t, c, "tidy-check")
		expect(t, false, out, err)
		if !strings.Contains(out, "tidy-check: выполните `go mod tidy` в . и закоммитьте go.mod и go.sum") {
			t.Fatalf("нет подсказки:\n%s", out)
		}
	})
	t.Run("examples: tidy-check на чистой копии", func(t *testing.T) {
		out, err := task(t, filepath.Join(good, "examples"), "tidy-check")
		expect(t, true, out, err)
	})
	// Как PR Renovate до v0.6.0 (pg #4): корень обновлён, examples/ с replace ../ — нет.
	t.Run("examples: корень обновлён без tidy в examples — tidy-check падает с подсказкой", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		for _, args := range [][]string{{"get", "golang.org/x/sys@v0.50.0"}, {"mod", "tidy"}} {
			if out, err := run(t, c, nil, "go", args...); err != nil {
				t.Fatalf("go %v: %v\n%s", args, err, out)
			}
		}
		out, err := task(t, filepath.Join(c, "examples"), "tidy-check")
		expect(t, false, out, err)
		if !strings.Contains(out, "tidy-check: выполните `go mod tidy` в examples и закоммитьте go.mod и go.sum") {
			t.Fatalf("нет подсказки с каталогом examples:\n%s", out)
		}
	})
	// go:generate запускает инструмент манифеста по имени (как buf generate в examples/ httpserver):
	// generate-check кладёт обёртки tool shims первыми в PATH, версия — закреплённая в манифесте.
	t.Run("generate-check: go:generate вызывает инструмент манифеста по имени", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "tools.go"),
			"package greet\n\n//go:generate sh -c \"gotestsum --version > gotestsum.version\"\n")
		writeFile(t, filepath.Join(c, ".gitignore"), "gotestsum.version\n")
		gitCommit(t, c, "go:generate с инструментом")
		out, err := task(t, c, "generate-check")
		expect(t, true, out, err)
		if v := readFile(t, filepath.Join(c, "greet", "gotestsum.version")); !strings.Contains(v, "1.13.0") {
			t.Fatalf("gotestsum --version: %q, ожидалась версия манифеста 1.13.0", v)
		}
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

	t.Run("lint на фикстуре: код 0, SARIF и Code Climate в .ci-out", func(t *testing.T) {
		o, err := task(t, fixture, "lint")
		expect(t, true, o, err)
		for _, f := range []string{"lint.sarif", "lint.codeclimate.json"} {
			if !fileExists(out(f)) {
				t.Fatalf("нет .ci-out/%s", f)
			}
		}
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
	t.Run("lint видит файлы с тегом integration (build-tags эталона)", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "seed_integration_test.go"),
			"//go:build integration\n\npackage greet_test\n\nimport \"math/rand\"\n\nvar _ = rand.Int\n")
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "seed_integration_test.go") || !strings.Contains(out, "depguard") {
			t.Fatalf("нет находки depguard в seed_integration_test.go:\n%s", tail(out, 20))
		}
	})
	t.Run("lint падает на net/http в greet (depguard)", func(t *testing.T) {
		c := makeCopy(t, "go-library")
		writeFile(t, filepath.Join(c, "greet", "status.go"),
			"package greet\n\nimport \"net/http\"\n\n// StatusOK — код успешного ответа.\nconst StatusOK = http.StatusOK\n")
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(readFile(t, filepath.Join(c, ".ci-out", "lint.sarif")), `"uri":"greet/status.go"`) &&
			!strings.Contains(readFile(t, filepath.Join(c, ".ci-out", "lint.sarif")), `"uri": "greet/status.go"`) {
			t.Fatal("в lint.sarif нет находки по greet/status.go")
		}
		if !strings.Contains(readFile(t, filepath.Join(c, ".ci-out", "lint.codeclimate.json")), "greet/status.go") {
			t.Fatal("в lint.codeclimate.json нет находки по greet/status.go")
		}
		if !strings.Contains(out, "depguard") {
			t.Fatalf("depguard в выводе не найден:\n%s", tail(out, 20))
		}
	})
	t.Run("модуль в подкаталоге репозитория: пути lint и Cobertura от корня", func(t *testing.T) {
		c := nestedCopy(t, "go-library", "sub/lib")
		writeFile(t, filepath.Join(c, "greet", "status.go"),
			"package greet\n\nimport \"net/http\"\n\n// StatusOK — код успешного ответа.\nconst StatusOK = http.StatusOK\n")
		o, err := task(t, c, "lint")
		expect(t, false, o, err)
		if s := readFile(t, filepath.Join(c, ".ci-out", "lint.sarif")); !strings.Contains(s, "sub/lib/greet/status.go") {
			t.Fatalf("SARIF без префикса sub/lib/:\n%s", tail(s, 30))
		}
		if s := readFile(t, filepath.Join(c, ".ci-out", "lint.codeclimate.json")); !strings.Contains(s, `"sub/lib/greet/status.go"`) {
			t.Fatalf("Code Climate без префикса:\n%s", s)
		}
		if err := os.Remove(filepath.Join(c, "greet", "status.go")); err != nil {
			t.Fatal(err)
		}
		o, err = task(t, c, "test")
		expect(t, true, o, err)
		if !strings.Contains(readFile(t, filepath.Join(c, ".ci-out", "coverage.xml")), `filename="sub/lib/greet/greet.go"`) {
			t.Fatal("Cobertura без префикса sub/lib/")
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

// TestFixtureIgnoresGoCache — компоненты GitLab держат кеш модулей и сборки Go в каталоге проекта
// (.go/mod, .go/cache). Мусор там не должен попадать в lint, test, tidy-check и generate-check.
func TestFixtureIgnoresGoCache(t *testing.T) {
	parallel(t)
	c := makeCopy(t, "go-library")
	// .gitignore потребителя на GitLab: .ci-out/ и .go/ (README).
	writeFile(t, filepath.Join(c, ".gitignore"), ".bin/\n.golangci.yml\n.ci-out/\n.task/\n.go/\n")
	gitCommit(t, c, "gitignore")
	for _, d := range []string{filepath.Join(".go", "mod", "x"), filepath.Join(".go", "cache")} {
		if err := os.MkdirAll(filepath.Join(c, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(c, ".go", "mod", "x", "bad.go"), "package x\n\nfunc broken( {\n")
	writeFile(t, filepath.Join(c, ".go", "cache", "junk"), "junk\n")
	// generate-check первым: он проверяет, что в дереве нет неотслеживаемых файлов.
	for _, name := range []string{"generate-check", "tidy-check", "lint", "test"} {
		t.Run(name, func(t *testing.T) {
			out, err := task(t, c, name)
			expect(t, true, out, err)
		})
	}
	// Потребитель забыл .go/ в .gitignore: generate-check всё равно не считает кеш новыми файлами,
	// а настоящий неотслеживаемый файл по-прежнему находит.
	t.Run("generate-check без .go/ в .gitignore", func(t *testing.T) {
		writeFile(t, filepath.Join(c, ".gitignore"), ".bin/\n.golangci.yml\n.ci-out/\n.task/\n")
		// Только .gitignore: gitCommit (add -A) закоммитил бы и .go/.
		for _, args := range [][]string{{"add", ".gitignore"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "gitignore without .go"}} {
			if out, err := run(t, c, nil, "git", args...); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		if out, _ := run(t, c, nil, "git", "status", "--porcelain", "--untracked-files=all"); !strings.Contains(out, ".go/") {
			t.Fatalf(".go/ не виден git как неотслеживаемый — проверка ничего не проверяет:\n%s", out)
		}
		out, err := task(t, c, "generate-check")
		expect(t, true, out, err)
		writeFile(t, filepath.Join(c, "new.txt"), "x\n")
		out, err = task(t, c, "generate-check")
		expect(t, false, out, err)
		if !strings.Contains(out, "new.txt") || strings.Contains(out, ".go/") {
			t.Fatalf("ожидался только new.txt среди новых файлов:\n%s", tail(out, 20))
		}
	})
}

func TestFixtureService(t *testing.T) {
	parallel(t)
	root := repoRoot(t)
	service := filepath.Join(root, "tests", "go-service")
	t.Cleanup(func() {
		_ = os.RemoveAll(filepath.Join(service, ".ci-out"))
		for _, f := range []string{".golangci.yml"} {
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
		// Шаблон — сам go-platform-ci: у него есть теги vX.Y.Z (у шаблона на GitHub репозитория ещё нет).
		out, err := task(t, c, "--parallel", "lint", "arch-lint", "platform-upgrade", "TEMPLATE_URL=https://github.com/a1exv1/go-platform-ci.git")
		expect(t, true, out, err)
		if !strings.Contains(out, "current=v0.1.0 latest=v") {
			t.Fatalf("platform-upgrade не напечатал current=… latest=…:\n%s", tail(out, 20))
		}
		if env := readFile(t, filepath.Join(c, ".ci-out", "platform-upgrade.env")); !strings.Contains(env, "PLATFORM_CI_TEMPLATE_UPGRADE=true\n") {
			t.Fatalf("platform-upgrade.env: %q", env)
		}
		if !fileExists(filepath.Join(c, ".ci-out", "summary", "platform-upgrade.md")) {
			t.Fatal("нет summary/platform-upgrade.md")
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
	t.Run("service: forbidigo — свой ServeMux, srv.ListenAndServe и httptest разрешены", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		writeFile(t, filepath.Join(c, "internal", "app", "serve.go"), `package app

import (
	"net/http"
	"time"
)

// Serve — сервер на своём *http.ServeMux: forbidigo профиля золотого пути его не трогает.
func Serve(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: time.Second}
	return srv.ListenAndServe() //nolint:wrapcheck // фикстура
}
`)
		writeFile(t, filepath.Join(c, "internal", "app", "serve_test.go"), `package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServeHTTPTest(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	defer ts.Close()
	if ts.URL == "" {
		t.Fatal("нет адреса")
	}
}
`)
		out, err := task(t, c, "lint")
		expect(t, true, out, err)
	})
	t.Run("service: forbidigo — http.HandleFunc (DefaultServeMux) запрещён", func(t *testing.T) {
		c := makeCopy(t, "go-service")
		writeFile(t, filepath.Join(c, "internal", "app", "register.go"), `package app

import "net/http"

// Register регистрирует обработчик на глобальном DefaultServeMux.
func Register() {
	http.HandleFunc("/x", func(http.ResponseWriter, *http.Request) {})
}
`)
		out, err := task(t, c, "lint")
		expect(t, false, out, err)
		if !strings.Contains(out, "internal/app/register.go:7") || !strings.Contains(out, "forbidigo") {
			t.Fatalf("нет находки forbidigo:\n%s", tail(out, 20))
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
		env := readFile(t, filepath.Join(c, ".ci-out", "image.env"))
		m := regexp.MustCompile(`(?m)^PLATFORM_CI_IMAGE=(.+)$`).FindStringSubmatch(env)
		if m == nil || !strings.Contains(env, "PLATFORM_CI_PUSHED=false\n") || !strings.Contains(env, "PLATFORM_CI_BUILD_VERSION=v9.9.9\n") {
			t.Fatalf("image.env:\n%s", env)
		}
		img := m[1]
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != img {
			t.Fatalf("последняя строка stdout %q, а PLATFORM_CI_IMAGE %q", last, img)
		}
		if !fileExists(filepath.Join(c, ".ci-out", "summary", "image.md")) {
			t.Fatal("нет summary/image.md")
		}
		// ko добавляет теги latest и версии — их тоже убираем.
		t.Cleanup(func() {
			repo := img[:strings.LastIndex(img, ":")]
			_, _ = run(t, c, nil, "docker", "rmi", "-f", img, repo+":latest", repo+":v9.9.9")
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

// TestFixtureToolsDownloaded: gotestsum и golangci-lint ставятся platform-ci tool в .bin/tools/<имя>/<версия>/,
// а .bin/golangci-lint — тот же файл (жёсткая ссылка) или копия с тем же sha256.
func TestFixtureToolsDownloaded(t *testing.T) {
	parallel(t)
	dir := makeCopy(t, "go-library")
	// Свой каталог инструментов: тест проверяет именно скачивание, а не общий кеш прогона.
	tools := filepath.Join(dir, ".bin", "tools")
	o, err := run(t, dir, []string{"PLATFORM_CI_TOOLS_DIR=" + tools}, "task", "-d", dir, "test", "lint")
	expect(t, true, o, err)

	gotestsum := filepath.Join(tools, "gotestsum", "v1.13.0", "gotestsum")
	lint := filepath.Join(tools, "golangci-lint", "v2.16.0", "golangci-lint")
	for _, p := range []string{gotestsum, lint} {
		if !fileExists(p) {
			t.Fatalf("нет %s:\n%s", p, tail(o, 20))
		}
	}
	sum := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}
	if sum(filepath.Join(dir, ".bin", "golangci-lint")) != sum(lint) {
		t.Fatal(".bin/golangci-lint отличается от бинарника golangci-lint v2.16.0")
	}
}
