//go:build renovate

package fixtures

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// renovateVersion — версия renovate из корневого Taskfile.yml (RENOVATE_VERSION, её обновляет Renovate).
func renovateVersion(t *testing.T) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*RENOVATE_VERSION:\s*"([^"]+)"`).FindStringSubmatch(readFile(t, filepath.Join(repoRoot(t), "Taskfile.yml")))
	if m == nil {
		t.Fatal("RENOVATE_VERSION в Taskfile.yml не найден")
	}
	return m[1]
}

// minNode — минимальный Node.js для renovate RENOVATE_VERSION (engines.node пакета renovate 45: >=24.10.0).
var minNode = [2]int{24, 10}

// requireNode падает (а не пропускает тест), если Node.js нет или он старше minNode.
func requireNode(t *testing.T) {
	t.Helper()
	want := fmt.Sprintf("%d.%d", minNode[0], minNode[1])
	out, err := exec.Command("node", "--version").Output()
	if err != nil {
		t.Fatalf("нужен Node.js %s+ (npx renovate): %v", want, err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	parts := strings.SplitN(v, ".", 3)
	major, _ := strconv.Atoi(parts[0])
	minor := 0
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if major < minNode[0] || (major == minNode[0] && minor < minNode[1]) {
		t.Fatalf("нужен Node.js %s+ (npx renovate), найден %s", want, v)
	}
}

type dep struct {
	DepName       string `json:"depName"`
	CurrentValue  string `json:"currentValue"`
	CurrentDigest string `json:"currentDigest"`
	Datasource    string `json:"datasource"`
	DepType       string `json:"depType"`
	Updates       []struct {
		NewValue   string `json:"newValue"`
		NewDigest  string `json:"newDigest"`
		BranchName string `json:"branchName"`
	} `json:"updates"`
}

type packageFile struct {
	PackageFile string `json:"packageFile"`
	Deps        []dep  `json:"deps"`
}

type extracted struct {
	manager, file string
	dep
}

func TestRenovateExtract(t *testing.T) {
	requireNode(t)
	root := repoRoot(t)
	version := renovateVersion(t)
	work := t.TempDir()
	repo := filepath.Join(work, "repo")
	for _, d := range []string{".github/workflows", "docs/fixture", "taskfiles"} {
		if err := os.MkdirAll(filepath.Join(repo, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lib := filepath.Join(root, "tests", "go-library")
	for _, f := range []string{"go.mod", "go.sum"} {
		if fileExists(filepath.Join(lib, f)) {
			writeFile(t, filepath.Join(repo, f), readFile(t, filepath.Join(lib, f)))
		}
	}
	for _, f := range []string{"go.yml", "service.yml"} {
		writeFile(t, filepath.Join(repo, "taskfiles", f), readFile(t, filepath.Join(root, "taskfiles", f)))
	}
	// Потребитель: оба include и версия ci в Taskfile.
	writeFile(t, filepath.Join(repo, "Taskfile.yml"), `version: "3"
includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
    flatten: true
  service:
    taskfile: "https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0"
    flatten: true
`)
	writeFile(t, filepath.Join(repo, ".github/workflows/ci.yml"), `name: ci
on: [push]
jobs:
  ci:
    uses: a1exv1/go-platform-ci/.github/workflows/go-library.yml@v0.1.0
`)
	// Настоящие go-library.yml и go-service.yml: версии Go в env, версия Task во входе task-version, actions по SHA.
	for _, f := range []string{"go-library.yml", "go-service.yml"} {
		writeFile(t, filepath.Join(repo, ".github/workflows", f), readFile(t, filepath.Join(root, ".github/workflows", f)))
	}
	// Тег пресета: не в корне, чтобы Renovate не принял его за конфиг тестового репозитория.
	writeFile(t, filepath.Join(repo, "docs/fixture/renovate.json"), `{ "extends": ["github>a1exv1/go-platform-ci//renovate/library#v0.1.0"] }`+"\n")
	// Конфигурация прогона — копия пресета default как глобальная (локально github> не разрешить).
	config := filepath.Join(work, "config.json")
	writeFile(t, config, readFile(t, filepath.Join(root, "renovate/default.json")))
	if out, err := run(t, repo, nil, "git", "init", "-q"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	gitCommit(t, repo, "fixture")

	cmd := exec.Command("npx", "--yes", "--package", "renovate@"+version, "renovate", "--platform=local", "--dry-run=extract")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "RENOVATE_CONFIG_FILE="+config, "LOG_LEVEL=debug", "LOG_FORMAT=json")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	logOut, err := cmd.Output()
	if err != nil {
		t.Fatalf("renovate --dry-run=extract: %v\n%s", err, tail(stderr.String(), 20))
	}

	// В debug-логе сообщение "Extracted dependencies" содержит packageFiles.<менеджер>[].{packageFile,deps}.
	var files map[string][]packageFile
	sc := bufio.NewScanner(strings.NewReader(string(logOut)))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var line struct {
			Msg          string                   `json:"msg"`
			PackageFiles map[string][]packageFile `json:"packageFiles"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Msg == "Extracted dependencies" {
			files = line.PackageFiles
		}
	}
	if files == nil {
		t.Fatal("в логе Renovate нет сообщения 'Extracted dependencies' с packageFiles (формат лога изменился?)")
	}
	var flat []extracted
	for m, pfs := range files {
		for _, pf := range pfs {
			for _, d := range pf.Deps {
				flat = append(flat, extracted{m, pf.PackageFile, d})
			}
		}
	}
	count := func(manager, file, name, value, datasource string) int {
		n := 0
		for _, e := range flat {
			if e.manager == manager && e.file == file && e.DepName == name &&
				(value == "" || e.CurrentValue == value) && (datasource == "" || e.Datasource == datasource) {
				n++
			}
		}
		return n
	}
	has := func(manager, file, name, value, datasource string) {
		t.Helper()
		t.Run("извлечено: "+name+" "+value+" ("+file+")", func(t *testing.T) {
			if count(manager, file, name, value, datasource) == 0 {
				t.Errorf("не извлечено: manager=%s файл=%s depName=%s версия=%s datasource=%s", manager, file, name, value, datasource)
			}
		})
	}

	// Аннотации taskfiles/*.yml: образ KO_BASE_IMAGE (версии инструментов теперь в манифесте).
	has("regex", "taskfiles/service.yml", "gcr.io/distroless/static-debian13", "nonroot", "docker")
	// ci: оба ?ref= в Taskfile, вызов workflow и тег пресета.
	has("regex", "Taskfile.yml", "a1exv1/go-platform-ci", "v0.1.0", "github-tags")
	has("regex", "docs/fixture/renovate.json", "a1exv1/go-platform-ci", "v0.1.0", "github-tags")
	has("github-actions", ".github/workflows/ci.yml", "a1exv1/go-platform-ci", "v0.1.0", "github-tags")
	// go-library.yml: обе версии Go из env и actions, закреплённые SHA с тегом в комментарии.
	gl, gs := ".github/workflows/go-library.yml", ".github/workflows/go-service.yml"
	glText := readFile(t, filepath.Join(root, gl))
	envVer := func(name string) string {
		m := regexp.MustCompile(`(?m)^  ` + name + `: "([^"]+)"`).FindStringSubmatch(glText)
		if m == nil {
			t.Fatalf("%s в %s не найден", name, gl)
		}
		return m[1]
	}
	has("regex", gl, "golang", envVer("GO_OLDSTABLE"), "golang-version")
	has("regex", gl, "golang", envVer("GO_STABLE"), "golang-version")
	has("github-actions", gl, "actions/checkout", "v7.0.1", "github-tags")
	has("github-actions", gl, "actions/setup-go", "v7.1.0", "github-tags")
	has("github-actions", gl, "github/codeql-action", "v4.39.7", "github-tags")
	// Версия Task по умолчанию во входе task-version (значение без v, как ждёт setup-task).
	taskVer := func(f string) string {
		m := regexp.MustCompile(`(?s)\n      task-version:.*?default: "([^"]+)"`).FindStringSubmatch(readFile(t, filepath.Join(root, f)))
		if m == nil {
			t.Fatalf("task-version в %s не найден", f)
		}
		return m[1]
	}
	has("regex", gl, "go-task/task", taskVer(gl), "github-releases")
	has("regex", gs, "go-task/task", taskVer(gs), "github-releases")

	t.Run("actions в go-library.yml закреплены SHA", func(t *testing.T) {
		sha := regexp.MustCompile(`^[0-9a-f]{40}$`)
		pinned := 0
		for _, e := range flat {
			if e.manager != "github-actions" || e.file != gl || e.DepType != "action" {
				continue
			}
			if !sha.MatchString(e.CurrentDigest) {
				t.Errorf("action без SHA: %s", e.DepName)
			}
			pinned++
		}
		if pinned < 6 {
			t.Errorf("закреплено SHA: %d, ожидалось не меньше 6", pinned)
		}
	})
	t.Run("KO_BASE_IMAGE извлечён один раз", func(t *testing.T) {
		if n := count("regex", "taskfiles/service.yml", "gcr.io/distroless/static-debian13", "", ""); n != 1 {
			t.Errorf("извлечён %d раз", n)
		}
	})
	t.Run("оба ?ref= в Taskfile извлечены", func(t *testing.T) {
		if n := count("regex", "Taskfile.yml", "a1exv1/go-platform-ci", "", ""); n != 2 {
			t.Errorf("найдено %d, ожидалось 2", n)
		}
	})
}

// Статические проверки пресетов: правила, которые нельзя потерять при правке JSON.
func TestRenovatePresets(t *testing.T) {
	root := repoRoot(t)
	type rule struct {
		Description                string   `json:"description"`
		MatchPackageNames          []string `json:"matchPackageNames"`
		MatchDatasources           []string `json:"matchDatasources"`
		MatchUpdateTypes           []string `json:"matchUpdateTypes"`
		GroupName                  string   `json:"groupName"`
		Enabled                    *bool    `json:"enabled"`
		SeparateMinorPatch         *bool    `json:"separateMinorPatch"`
		DependencyDashboardApprove *bool    `json:"dependencyDashboardApproval"`
		ExtractVersion             string   `json:"extractVersion"`
	}
	type preset struct {
		PackageRules      []rule   `json:"packageRules"`
		PostUpdateOptions []string `json:"postUpdateOptions"`
		Extends           []string `json:"extends"`
		SemanticCommits   string   `json:"semanticCommits"`
	}
	load := func(name string) preset {
		var p preset
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", name))), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	eq := func(a []string, b ...string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }
	isTrue := func(b *bool) bool { return b != nil && *b }
	isFalse := func(b *bool) bool { return b != nil && !*b }
	def := load("default.json")
	any := func(p preset, f func(rule) bool) int {
		n := 0
		for _, r := range p.PackageRules {
			if f(r) {
				n++
			}
		}
		return n
	}
	checks := []struct {
		name string
		ok   bool
	}{
		{"в default.json одно правило группы go-platform-ci", any(def, func(r rule) bool { return r.GroupName == "go-platform-ci" }) == 1},
		{"golang-version: патчи отделены от минора (separateMinorPatch)", any(def, func(r rule) bool {
			return eq(r.MatchDatasources, "golang-version") && isTrue(r.SeparateMinorPatch) && r.MatchUpdateTypes == nil
		}) > 0},
		{"golang-version: минор выключен", any(def, func(r rule) bool {
			return eq(r.MatchDatasources, "golang-version") && eq(r.MatchUpdateTypes, "minor") && isFalse(r.Enabled)
		}) > 0},
		{"мажоры всех зависимостей — через Dependency Dashboard", any(def, func(r rule) bool {
			return r.MatchDatasources == nil && r.MatchPackageNames == nil && eq(r.MatchUpdateTypes, "major") && isTrue(r.DependencyDashboardApprove)
		}) > 0},
		// gomodTidyAll (подразумевает gomodTidy) прибирает и модули с локальным replace на обновлённый (examples/):
		// без него PR бота оставляет examples/go.sum старым (ADR 0010). С gomodMassage несовместим (документация renovate).
		{"postUpdateOptions: [gomodTidyAll]", strings.Join(def.PostUpdateOptions, ",") == "gomodTidyAll"},
		{"semanticCommits: enabled (в репозитории с короткой историей auto даёт «Update dependency …»)", def.SemanticCommits == "enabled"},
		{"go-task/task: версия из тега без префикса v (extractVersion) только для github-releases", any(def, func(r rule) bool {
			return eq(r.MatchPackageNames, "go-task/task") && eq(r.MatchDatasources, "github-releases") && r.ExtractVersion == `^v(?<version>\d+\.\d+\.\d+)$`
		}) == 1 && any(def, func(r rule) bool {
			return eq(r.MatchPackageNames, "go-task/task") && strings.Contains(strings.Join(r.MatchDatasources, ","), "github-release-attachments")
		}) == 0},
	}
	// minimumReleaseAge: null у пакетов платформы. В Go null и отсутствие ключа неразличимы, поэтому — сырой JSON.
	var raw struct {
		PackageRules []map[string]json.RawMessage `json:"packageRules"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", "default.json"))), &raw); err != nil {
		t.Fatal(err)
	}
	noDelay := 0
	for _, r := range raw.PackageRules {
		var names []string
		_ = json.Unmarshal(r["matchPackageNames"], &names)
		if age, ok := r["minimumReleaseAge"]; ok && string(age) == "null" &&
			eq(names, "a1exv1/go-platform-*", "github.com/a1exv1/go-platform-*", "gitlab.com/a1exv1/go-platform-*") && len(r) == 3 {
			noDelay++
		}
	}
	checks = append(checks, struct {
		name string
		ok   bool
	}{
		"пакеты a1exv1/go-platform-* (теги, Go-модули, компоненты GitLab) — без minimumReleaseAge, остальное — 3 дня",
		noDelay == 1 && strings.Contains(readFile(t, filepath.Join(root, "renovate", "default.json")), `"minimumReleaseAge": "3 days"`),
	})
	svc := load("service.json")
	checks = append(checks,
		struct {
			name string
			ok   bool
		}{"service.json: модули платформы не выключены (ADR 0008)", any(svc, func(r rule) bool {
			return eq(r.MatchPackageNames, "github.com/a1exv1/go-platform-*") && isFalse(r.Enabled)
		}) == 0},
		struct {
			name string
			ok   bool
		}{"service.json: одно правило группы go-platform modules для github.com/a1exv1/go-platform-*", any(svc, func(r rule) bool {
			return eq(r.MatchPackageNames, "github.com/a1exv1/go-platform-*") && r.GroupName == "go-platform modules"
		}) == 1},
	)
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if !c.ok {
				t.Fail()
			}
		})
	}
}

// extractDeps запускает сухой прогон Renovate по каталогу repo с пресетом default как глобальной конфигурацией
// и возвращает все извлечённые зависимости.
func extractDeps(t *testing.T, repo string) []extracted {
	t.Helper()
	flat, _ := renovateDryRun(t, repo, "extract", "Extracted dependencies")
	return flat
}

// lookupDeps — то же, но с поиском обновлений (сеть): зависимости несут updates. Для github-release-attachments
// Renovate требует токен GitHub: берётся из GITHUB_COM_TOKEN, GITHUB_TOKEN, GH_TOKEN или `gh auth token`.
func lookupDeps(t *testing.T, repo string) []extracted {
	t.Helper()
	flat, _ := lookupDepsProblems(t, repo)
	return flat
}

// lookupDepsProblems — lookupDeps плюс «Repository Problems» прогона (то, что Renovate выводит в панель).
// Предупреждение о пресете владельца отброшено: на платформе local его нет всегда.
func lookupDepsProblems(t *testing.T, repo string) ([]extracted, []string) {
	t.Helper()
	flat, problems := renovateDryRun(t, repo, "lookup", "packageFiles with updates", "RENOVATE_GITHUB_COM_TOKEN="+githubToken(t))
	var out []string
	for _, p := range problems {
		if !strings.Contains(p, "default owner preset") {
			out = append(out, p)
		}
	}
	return flat, out
}

func githubToken(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"GITHUB_COM_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if v := os.Getenv(name); v != "" {
			return v
		}
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		return strings.TrimSpace(string(out))
	}
	t.Fatal("нужен токен GitHub для поиска обновлений: GITHUB_TOKEN или gh auth login")
	return ""
}

// renovateDryRun запускает renovate --dry-run=<mode> и разбирает packageFiles из сообщения debug-лога msg
// и список «repository problems».
func renovateDryRun(t *testing.T, repo, mode, msg string, env ...string) ([]extracted, []string) {
	t.Helper()
	requireNode(t)
	root := repoRoot(t)
	config := filepath.Join(t.TempDir(), "config.json")
	// Пресет в renovate.json репозитория — глобальная конфигурация пуста, иначе customManagers сложатся дважды.
	global := readFile(t, filepath.Join(root, "renovate/default.json"))
	if fileExists(filepath.Join(repo, "renovate.json")) {
		global = "{}\n"
	}
	writeFile(t, config, global)
	if out, err := run(t, repo, nil, "git", "init", "-q"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	gitCommit(t, repo, "fixture")
	cmd := exec.Command("npx", "--yes", "--package", "renovate@"+renovateVersion(t), "renovate", "--platform=local", "--dry-run="+mode)
	cmd.Dir = repo
	cmd.Env = append(append(os.Environ(), "RENOVATE_CONFIG_FILE="+config, "LOG_LEVEL=debug", "LOG_FORMAT=json"), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	logOut, err := cmd.Output()
	if err != nil {
		t.Fatalf("renovate --dry-run=%s: %v\n%s", mode, err, tail(stderr.String(), 20))
	}
	var files map[string][]packageFile
	var problems []string
	sc := bufio.NewScanner(strings.NewReader(string(logOut)))
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var line struct {
			Msg          string                   `json:"msg"`
			PackageFiles map[string][]packageFile `json:"packageFiles"` // "Extracted dependencies"
			Config       map[string][]packageFile `json:"config"`       // "packageFiles with updates"
			RepoProblems []string                 `json:"repoProblems"` // "repository problems"
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Msg == "repository problems" {
			problems = line.RepoProblems
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Msg == msg {
			files = line.PackageFiles
			if files == nil {
				files = line.Config
			}
		}
	}
	if files == nil {
		t.Fatalf("в логе Renovate нет сообщения %q с packageFiles (формат лога изменился?)", msg)
	}
	var flat []extracted
	for m, pfs := range files {
		for _, pf := range pfs {
			for _, d := range pf.Deps {
				flat = append(flat, extracted{m, pf.PackageFile, d})
			}
		}
	}
	return flat, problems
}

// TestRenovateExamplesModule: модуль examples/ (второй go.mod с replace ../ и свой Taskfile.yml) Renovate
// читает так же, как корень: config:recommended исключает **/examples/** (:ignoreModulesAndTests), пресет
// возвращает каталог в обход. Каталоги тестов (tests/) по-прежнему исключены. Пресет кладётся в renovate.json
// репозитория: ignorePaths глобальной конфигурации перекрывается конфигурацией репозитория.
func TestRenovateExamplesModule(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	taskfile := `version: "3"
includes:
  go:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.4.0
    flatten: true
`
	for _, d := range []string{"", "examples", "tests/fixture"} {
		writeFile(t, filepath.Join(repo, d, "Taskfile.yml"), taskfile)
	}
	writeFile(t, filepath.Join(repo, "go.mod"), "module example.com/lib\n\ngo 1.26\n\nrequire github.com/google/uuid v1.5.0\n")
	writeFile(t, filepath.Join(repo, "examples", "go.mod"), "module example.com/lib/examples\n\ngo 1.26\n\nreplace example.com/lib => ../\n\nrequire (\n\texample.com/lib v0.0.0-00010101000000-000000000000\n\tgithub.com/google/uuid v1.5.0\n)\n")
	writeFile(t, filepath.Join(repo, "renovate.json"), readFile(t, filepath.Join(root, "renovate", "default.json")))
	flat, _ := renovateDryRun(t, repo, "extract", "Extracted dependencies")
	for _, c := range []struct {
		manager, file, name string
		want                int
	}{
		{"regex", "Taskfile.yml", "a1exv1/go-platform-ci", 1},
		{"regex", "examples/Taskfile.yml", "a1exv1/go-platform-ci", 1},
		{"gomod", "examples/go.mod", "github.com/google/uuid", 1},
		{"regex", "tests/fixture/Taskfile.yml", "a1exv1/go-platform-ci", 0},
	} {
		if n := countDeps(flat, c.manager, c.file, c.name, "", ""); n != c.want {
			t.Errorf("%s: %s извлечён %d раз, ожидалось %d", c.file, c.name, n, c.want)
		}
	}
}

// presetWithParent собирает пресет name (renovate/<name>.json, extends ["./default"]) с default.json в один
// JSON для renovate.json тестового репозитория: на платформе local ссылки ./default не разрешаются.
// packageRules — сначала default, затем name, как при extends.
func presetWithParent(t *testing.T, name string) string {
	t.Helper()
	root := repoRoot(t)
	var def, child map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", "default.json"))), &def); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", name+".json"))), &child); err != nil {
		t.Fatal(err)
	}
	if ext, _ := child["extends"].([]any); len(ext) != 1 || ext[0] != "./default" {
		t.Fatalf("%s.json: extends %v, ожидалось [./default]", name, child["extends"])
	}
	for k, v := range child {
		switch k {
		case "extends", "$schema", "description":
		case "packageRules":
			def[k] = append(def[k].([]any), v.([]any)...)
		default:
			def[k] = v
		}
	}
	b, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// TestRenovateLibraryExamplesGoMod: пресет library и модуль examples/ (go.mod с replace ../). Обычное обновление
// не открывается ни в корне, ни в examples; уязвимость (OSV, x/crypto v0.58.0, GO-2026-5932) поднимается в обоих
// go.mod одной веткой; модули платформы в библиотеке тоже не обновляются (группа платформы — только в service).
func TestRenovateLibraryExamplesGoMod(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	reqs := "\tgithub.com/a1exv1/go-platform-core v0.4.0\n\tgithub.com/google/uuid v1.5.0\n\tgolang.org/x/crypto v0.58.0\n"
	writeFile(t, filepath.Join(repo, "go.mod"), "module example.com/lib\n\ngo 1.26\n\nrequire (\n"+reqs+")\n")
	writeFile(t, filepath.Join(repo, "examples", "go.mod"), "module example.com/lib/examples\n\ngo 1.26\n\nreplace example.com/lib => ../\n\nrequire (\n\texample.com/lib v0.0.0-00010101000000-000000000000\n"+reqs+")\n")
	writeFile(t, filepath.Join(repo, "renovate.json"), presetWithParent(t, "library"))
	flat, _ := renovateDryRun(t, repo, "full", "packageFiles with updates", "RENOVATE_GITHUB_COM_TOKEN="+githubToken(t))
	branches := map[string][]string{}
	for _, e := range flat {
		if e.manager != "gomod" {
			continue
		}
		for _, u := range e.Updates {
			branches[e.DepName] = append(branches[e.DepName], e.file+"@"+u.BranchName)
		}
	}
	for _, name := range []string{"github.com/google/uuid", "github.com/a1exv1/go-platform-core"} {
		if len(branches[name]) != 0 {
			t.Errorf("%s: обычное обновление открывается: %v", name, branches[name])
		}
	}
	crypto := branches["golang.org/x/crypto"]
	slices.Sort(crypto)
	if len(crypto) != 2 || !strings.HasPrefix(crypto[0], "examples/go.mod@") || !strings.HasPrefix(crypto[1], "go.mod@") ||
		strings.SplitN(crypto[0], "@", 2)[1] != strings.SplitN(crypto[1], "@", 2)[1] || !strings.Contains(crypto[0], "vulnerability") {
		t.Errorf("x/crypto [SECURITY]: ожидалась одна ветка уязвимости для go.mod и examples/go.mod, найдено %v", crypto)
	}
}

// TestRenovateIgnorePathsInSync: ignorePaths пресета — список :ignoreModulesAndTests той версии renovate, что
// в RENOVATE_VERSION, без **/examples/**. Обновление renovate, поменявшее список, видно здесь.
func TestRenovateIgnorePathsInSync(t *testing.T) {
	requireNode(t)
	root := repoRoot(t)
	out, err := exec.Command("npx", "--yes", "--package", "renovate@"+renovateVersion(t), "--",
		"node", "-e", `const p=require("path"),fs=require("fs");const b=fs.realpathSync(require("child_process").execSync("command -v renovate",{shell:"/bin/sh"}).toString().trim());let d=p.dirname(b);while(!fs.existsSync(p.join(d,"package.json")))d=p.dirname(d);process.stdout.write(d)`).Output()
	if err != nil {
		t.Fatalf("каталог пакета renovate: %v", err)
	}
	src := readFile(t, filepath.Join(strings.TrimSpace(string(out)), "dist", "config", "presets", "internal", "default.preset.js"))
	m := regexp.MustCompile(`(?s)ignoreModulesAndTests: \{.*?ignorePaths: \[(.*?)\]`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("в default.preset.js renovate нет ignoreModulesAndTests.ignorePaths (формат изменился?)")
	}
	var want []string
	for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
		if q[1] != "**/examples/**" {
			want = append(want, q[1])
		}
	}
	if len(want) == 0 {
		t.Fatal("список ignorePaths renovate пуст")
	}
	var def struct {
		IgnorePaths []string `json:"ignorePaths"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", "default.json"))), &def); err != nil {
		t.Fatal(err)
	}
	if strings.Join(def.IgnorePaths, "\n") != strings.Join(want, "\n") {
		t.Errorf("ignorePaths пресета:\n%v\nожидалось (renovate %s без **/examples/**):\n%v", def.IgnorePaths, renovateVersion(t), want)
	}
	// renovate.json самого ci заменяет список пресета (массив не сливается): тот же список без **/tests/**
	// (фикстуры читаются ради PR об уязвимостях, обычные обновления в них выключены правилом) плюс testdata.
	var own struct {
		IgnorePaths []string `json:"ignorePaths"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate.json"))), &own); err != nil {
		t.Fatal(err)
	}
	ownWant := slices.DeleteFunc(slices.Clone(want), func(p string) bool { return p == "**/tests/**" })
	if len(ownWant) != len(want)-1 {
		t.Fatalf("в списке renovate %s нет **/tests/**: пересмотрите renovate.json ci", renovateVersion(t))
	}
	if strings.Join(own.IgnorePaths, "\n") != strings.Join(append(ownWant, "**/testdata/**"), "\n") {
		t.Errorf("renovate.json: ignorePaths %v, ожидался список пресета без **/tests/** и с **/testdata/**", own.IgnorePaths)
	}
}

// TestRenovateOwnFixtures: renovate.json самого ci и фикстуры tests/. Обычное обновление в tests/**/go.mod не
// предлагается (правило enabled: false), уязвимость в нём поднимается веткой vulnerability, а корень обновляется
// как обычно. Уязвимость — из OSV (x/crypto v0.58.0, GO-2026-5932, прямая зависимость): на платформе local
// оповещений GitHub нет, поэтому osvVulnerabilityAlerts включается только в этом тесте. Ветку уязвимости поверх
// enabled: false даёт vulnerabilityAlerts.enabled: true в renovate.json: без него зависимость остаётся выключенной
// (проверено: тест падает). Оповещения Dependabot
// по tests/**/go.mod дают такое же правило уязвимости поверх enabled: false — подтверждается первым настоящим
// оповещением (ADR 0010).
func TestRenovateOwnFixtures(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	var def, own map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate", "default.json"))), &def); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate.json"))), &own); err != nil {
		t.Fatal(err)
	}
	if ext, _ := own["extends"].([]any); len(ext) != 1 || ext[0] != "local>a1exv1/go-platform-ci//renovate/default" {
		t.Fatalf("renovate.json: extends %v, ожидался пресет default с основной ветки", own["extends"])
	}
	// local> на платформе local не разрешается: пресет вставляется, как при extends (правила default — первыми).
	for k, v := range own {
		switch k {
		case "extends", "$schema", "description":
		case "packageRules":
			def[k] = append(def[k].([]any), v.([]any)...)
		default:
			def[k] = v
		}
	}
	def["osvVulnerabilityAlerts"] = true
	b, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "renovate.json"), string(b)+"\n")
	reqs := "\tgithub.com/google/uuid v1.5.0\n\tgolang.org/x/crypto v0.58.0\n"
	writeFile(t, filepath.Join(repo, "go.mod"), "module example.com/ci\n\ngo 1.26\n\nrequire github.com/google/uuid v1.5.0\n")
	writeFile(t, filepath.Join(repo, "tests", "go-library", "go.mod"), "module example.com/ci/tests/go-library\n\ngo 1.26\n\nrequire (\n"+reqs+")\n")
	flat, _ := renovateDryRun(t, repo, "full", "packageFiles with updates", "RENOVATE_GITHUB_COM_TOKEN="+githubToken(t))
	updates := func(file, name string) []string {
		var out []string
		for _, e := range flat {
			if e.manager == "gomod" && e.file == file && e.DepName == name {
				for _, u := range e.Updates {
					out = append(out, u.BranchName)
				}
			}
		}
		return out
	}
	if u := updates("go.mod", "github.com/google/uuid"); len(u) == 0 {
		t.Error("корень: обычное обновление uuid не предлагается — проверка не показательна")
	}
	if u := updates("tests/go-library/go.mod", "github.com/google/uuid"); len(u) != 0 {
		t.Errorf("tests/go-library: обычное обновление uuid предлагается: %v", u)
	}
	if u := updates("tests/go-library/go.mod", "golang.org/x/crypto"); len(u) != 1 || !strings.Contains(u[0], "vulnerability") {
		t.Errorf("tests/go-library: ожидалась одна ветка уязвимости x/crypto, найдено %v", u)
	}
}

// copyFiles копирует файлы каталога src (без вложенных каталогов) в dst.
func copyFiles(t *testing.T, src, dst string, names ...string) {
	t.Helper()
	for _, n := range names {
		writeFile(t, filepath.Join(dst, n), readFile(t, filepath.Join(src, n)))
	}
}

func countDeps(flat []extracted, manager, file, name, value, datasource string) int {
	n := 0
	for _, e := range flat {
		if e.manager == manager && e.file == file && e.DepName == name &&
			(value == "" || e.CurrentValue == value) && (datasource == "" || e.Datasource == datasource) {
			n++
		}
	}
	return n
}

// Потребитель на GitLab: компонент, ?ref= Taskfile и тег пресета извлечены и входят в одну группу.
func TestRenovateExtractGitLab(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	src := filepath.Join(root, "internal", "fixtures", "testdata", "gitlab-consumer")
	copyFiles(t, src, repo, ".gitlab-ci.yml", "Taskfile.yml")
	// Тег пресета не в корне: иначе Renovate примет его за конфиг тестового репозитория.
	writeFile(t, filepath.Join(repo, "docs/fixture/renovate.json"), readFile(t, filepath.Join(src, "renovate.json")))
	flat := extractDeps(t, repo)

	var comp, ref, preset []extracted
	for _, e := range flat {
		switch {
		case e.manager == "gitlabci" && e.file == ".gitlab-ci.yml" && strings.Contains(e.DepName, "a1exv1/go-platform-ci"):
			comp = append(comp, e)
		case e.manager == "regex" && e.file == "Taskfile.yml" && e.DepName == "a1exv1/go-platform-ci":
			ref = append(ref, e)
		case e.manager == "regex" && e.file == "docs/fixture/renovate.json" && e.DepName == "a1exv1/go-platform-ci":
			preset = append(preset, e)
		}
	}
	if len(comp) != 1 || len(ref) != 1 || len(preset) != 1 {
		t.Fatalf("компонент=%d ?ref=%d пресет=%d, ожидалось по одному\n%+v", len(comp), len(ref), len(preset), flat)
	}
	if comp[0].Datasource != "gitlab-tags" || comp[0].CurrentValue != "v0.3.0" {
		t.Errorf("компонент: datasource=%s версия=%s, ожидалось gitlab-tags v0.3.0", comp[0].Datasource, comp[0].CurrentValue)
	}
	if ref[0].CurrentValue != "v0.3.0" || preset[0].CurrentValue != "v0.3.0" {
		t.Errorf("?ref=%s пресет=%s, ожидалось v0.3.0", ref[0].CurrentValue, preset[0].CurrentValue)
	}

	// Одна группа. Это модель packageRule (имя пакета и datasource), а не прогон Renovate с группировкой.
	// Статически проверяем и порядок: правило ci должно быть последним среди правил с groupName, чтобы никакое
	// следующее правило не переопределило группу для тех же зависимостей.
	var def struct {
		PackageRules []struct {
			MatchPackageNames []string `json:"matchPackageNames"`
			MatchDatasources  []string `json:"matchDatasources"`
			GroupName         string   `json:"groupName"`
		} `json:"packageRules"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "renovate/default.json"))), &def); err != nil {
		t.Fatal(err)
	}
	for _, e := range []extracted{comp[0], ref[0], preset[0]} {
		name := e.DepName
		groups := map[string]bool{}
		for _, r := range def.PackageRules {
			if r.GroupName != "go-platform-ci" {
				continue
			}
			okName, okDS := false, len(r.MatchDatasources) == 0
			for _, n := range r.MatchPackageNames {
				okName = okName || n == name || strings.HasSuffix(name, "/"+n)
			}
			for _, d := range r.MatchDatasources {
				okDS = okDS || d == e.Datasource
			}
			if okName && okDS {
				groups[r.GroupName] = true
			}
		}
		for i, r := range def.PackageRules {
			if r.GroupName != "go-platform-ci" || i == len(def.PackageRules)-1 {
				continue
			}
			for _, later := range def.PackageRules[i+1:] {
				if later.GroupName != "" && later.GroupName != "go-platform-ci" {
					for _, n := range later.MatchPackageNames {
						if n == name || strings.HasSuffix(name, "/"+n) {
							t.Errorf("правило группы %q переопределяет go-platform-ci для %s", later.GroupName, name)
						}
					}
				}
			}
		}
		if len(groups) != 1 {
			t.Errorf("%s (%s, %s) не входит в группу go-platform-ci", e.file, name, e.Datasource)
		}
	}
}

// assertEachDepOnce: одну зависимость (файл, имя, версия) извлекает ровно один менеджер, а в шаблонах и
// .gitlab-ci.yml regex-менеджер извлекает не больше зависимостей, чем строк с аннотацией renovate.
func assertEachDepOnce(t *testing.T, root string, flat []extracted) {
	t.Helper()
	type key struct{ file, name, value string }
	managers := map[key]map[string]bool{}
	regexN := map[key]int{}
	for _, e := range flat {
		k := key{e.file, e.DepName, e.CurrentValue}
		if managers[k] == nil {
			managers[k] = map[string]bool{}
		}
		managers[k][e.manager] = true
		if e.manager == "regex" {
			regexN[k]++
		}
	}
	for k, m := range managers {
		if len(m) > 1 {
			t.Errorf("%s: %s %s извлекают несколько менеджеров: %v", k.file, k.name, k.value, m)
		}
	}
	// Файлы берём с диска, а не из результата Renovate: файл без извлечений тоже проверяется (0 == 0).
	perFile := map[string]int{}
	for k, n := range regexN {
		perFile[k.file] += n
	}
	files := []string{".gitlab-ci.yml"}
	entries, err := os.ReadDir(filepath.Join(root, "templates"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		files = append(files, "templates/"+e.Name())
	}
	texts := map[string]string{}
	for _, f := range files {
		texts[f] = readFile(t, filepath.Join(root, f))
	}
	for _, msg := range regexCountMismatches(files, texts, perFile) {
		t.Error(msg)
	}
}

var renovateAnnotation = regexp.MustCompile(`#\s*renovate(-pair)?:`)

// regexCountMismatches: в каждом файле regex-извлечений ровно столько, сколько строк с аннотацией
// (`# renovate:` и `# renovate-pair:`; пара — одна зависимость).
func regexCountMismatches(files []string, texts map[string]string, extracted map[string]int) []string {
	var out []string
	for _, f := range files {
		if want := len(renovateAnnotation.FindAllString(texts[f], -1)); extracted[f] != want {
			out = append(out, fmt.Sprintf("%s: regex извлёк %d зависимостей, строк с аннотацией %d", f, extracted[f], want))
		}
	}
	return out
}

// Негативная проверка: аннотация, которую regex не извлёк, обнаруживается.
func TestRenovateCountMismatchDetected(t *testing.T) {
	texts := map[string]string{"x.yml": "A: \"1\" # renovate: datasource=go depName=x\nB: 2\n"}
	if len(regexCountMismatches([]string{"x.yml"}, texts, nil)) != 1 {
		t.Error("файл с аннотацией и нулём извлечений не обнаружен")
	}
	if len(regexCountMismatches([]string{"x.yml"}, texts, map[string]int{"x.yml": 1})) != 0 {
		t.Error("ложное срабатывание при совпадении")
	}
}

// Шаблоны компонентов и корневой .gitlab-ci.yml: версии Go, образ docker, пара Task и образ glab.
func TestRenovateTaskDigest(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	entries, err := os.ReadDir(filepath.Join(root, "templates"))
	if err != nil {
		t.Fatal(err)
	}
	var tmpls []string
	for _, e := range entries {
		tmpls = append(tmpls, "templates/"+e.Name())
		copyFiles(t, filepath.Join(root, "templates"), filepath.Join(repo, "templates"), e.Name())
	}
	copyFiles(t, root, repo, ".gitlab-ci.yml", "Taskfile.yml")
	copyFiles(t, filepath.Join(root, "taskfiles"), filepath.Join(repo, "taskfiles"), "go.yml", "service.yml")
	for _, f := range []string{"go-library.yml", "go-service.yml", "release.yml", "platform-upgrade.yml"} {
		copyFiles(t, filepath.Join(root, ".github/workflows"), filepath.Join(repo, ".github/workflows"), f)
	}
	flat := extractDeps(t, repo)

	t.Run("пара Task: значение и digest каждого шаблона", func(t *testing.T) {
		for _, f := range tmpls {
			text := readFile(t, filepath.Join(root, f))
			version := regexp.MustCompile(`PLATFORM_CI_TASK_VERSION: "([^"]+)"`).FindStringSubmatch(text)
			sum := regexp.MustCompile(`PLATFORM_CI_TASK_SHA256: "([0-9a-f]{64})"`).FindStringSubmatch(text)
			if version == nil || sum == nil {
				continue // не каждый шаблон ставит Task
			}
			n := 0
			for _, e := range flat {
				if e.manager == "regex" && e.file == f && e.DepName == "go-task/task" {
					n++
					if e.CurrentValue != version[1] || e.CurrentDigest != sum[1] || e.Datasource != "github-release-attachments" {
						t.Errorf("%s: значение=%s digest=%s datasource=%s", f, e.CurrentValue, e.CurrentDigest, e.Datasource)
					}
				}
			}
			if n != 1 {
				t.Errorf("%s: пара Task извлечена %d раз, ожидалось 1", f, n)
			}
		}
	})
	t.Run("версии Go: массив и значение по умолчанию в каждом шаблоне", func(t *testing.T) {
		for _, f := range tmpls {
			text := readFile(t, filepath.Join(root, f))
			for _, m := range regexp.MustCompile(`"([0-9.]+)" # renovate: datasource=golang-version`).FindAllStringSubmatch(text, -1) {
				if countDeps(flat, "regex", f, "golang", m[1], "golang-version") == 0 {
					t.Errorf("%s: golang %s не извлечён", f, m[1])
				}
			}
		}
		for _, f := range []string{"templates/release.yml", "templates/platform-upgrade.yml"} {
			if countDeps(flat, "regex", f, "golang", "", "golang-version") == 0 {
				t.Errorf("%s: версия Go по умолчанию не извлечена", f)
			}
		}
	})
	t.Run("docker:dind в списке services", func(t *testing.T) {
		if countDeps(flat, "regex", "templates/go-service.yml", "docker", "29.10.2-dind", "docker") != 1 {
			t.Error("docker 29.10.2-dind не извлечён ровно один раз")
		}
	})
	t.Run("корневой .gitlab-ci.yml: версия Go и образ glab", func(t *testing.T) {
		if countDeps(flat, "regex", ".gitlab-ci.yml", "golang", "1.27.5", "golang-version") == 0 {
			t.Error("PLATFORM_CI_GO_VERSION не извлечён")
		}
		const glab = "registry.gitlab.com/gitlab-org/cli"
		if n := countDeps(flat, "gitlabci", ".gitlab-ci.yml", glab, "v1.140.0", ""); n != 1 {
			t.Errorf("образ glab: gitlabci извлёк %d раз, ожидалось 1", n)
		}
		if n := countDeps(flat, "regex", ".gitlab-ci.yml", glab, "", ""); n != 0 {
			t.Errorf("образ glab: regex извлёк %d раз, ожидалось 0", n)
		}
	})
	t.Run("каждая зависимость извлечена одним менеджером", func(t *testing.T) {
		assertEachDepOnce(t, root, flat)
	})
}

// Манифест инструментов: пара «version + checksums_sha256» — одна зависимость с currentDigest, запись из исходников
// (govulncheck) — зависимость без digest; число извлечений в каждом файле равно числу аннотаций.
func TestRenovateToolsetExtract(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	writeFile(t, filepath.Join(repo, "toolset/manifest.yaml"), readFile(t, filepath.Join(root, "toolset/manifest.yaml")))
	writeFile(t, filepath.Join(repo, ".platform-tools.yaml"), readFile(t, filepath.Join(root, ".platform-tools.yaml")))
	flat := extractDeps(t, repo)

	manifest := readFile(t, filepath.Join(root, "toolset/manifest.yaml"))
	entries := len(regexp.MustCompile(`(?m)^  - name:`).FindAllString(manifest, -1))
	pairs := len(regexp.MustCompile(`(?m)^    checksums_sha256:`).FindAllString(manifest, -1))
	if entries != 6 || pairs != 5 {
		t.Fatalf("манифест: записей %d, пар %d, ожидалось 6 и 5", entries, pairs)
	}
	total, digests := 0, 0
	for _, e := range flat {
		if e.manager != "regex" || e.file != "toolset/manifest.yaml" {
			continue
		}
		total++
		if e.CurrentDigest != "" {
			digests++
			if e.Datasource != "github-release-attachments" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(e.CurrentDigest) {
				t.Errorf("%s: datasource=%s digest=%q", e.DepName, e.Datasource, e.CurrentDigest)
			}
		}
	}
	if total != entries || digests != pairs {
		t.Errorf("извлечено %d зависимостей (%d с digest), ожидалось %d (%d)", total, digests, entries, pairs)
	}
	if countDeps(flat, "regex", "toolset/manifest.yaml", "golang.org/x/vuln", "v1.11.0", "go") != 1 {
		t.Error("govulncheck (datasource=go) не извлечён ровно один раз")
	}
	if countDeps(flat, "regex", "toolset/manifest.yaml", "bufbuild/buf", "", "github-release-attachments") != 1 {
		t.Error("buf не извлечён ровно один раз")
	}
	t.Run("аннотации и извлечения совпадают в манифесте и дополнении", func(t *testing.T) {
		files := []string{"toolset/manifest.yaml", ".platform-tools.yaml"}
		texts := map[string]string{}
		got := map[string]int{}
		for _, f := range files {
			texts[f] = readFile(t, filepath.Join(repo, f))
		}
		for _, e := range flat {
			if e.manager == "regex" {
				got[e.file]++
			}
		}
		for _, msg := range regexCountMismatches(files, texts, got) {
			t.Error(msg)
		}
	})
}

// Дополнения потребителя: запись из tests/go-service/.platform-tools.yaml извлекается как пара с digest
// и из файла автора, и из файла платформы (.platform-tools.platform.yaml) — по одной на файл.
// В прогоне файлы лежат вне tests/: config:recommended исключает каталоги tests из обхода Renovate.
func TestRenovateOverlayExtract(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	src := filepath.Join(root, "tests", "go-service", ".platform-tools.yaml")
	text := readFile(t, src)
	files := []string{"services/api/.platform-tools.yaml", "services/api/.platform-tools.platform.yaml"}
	for _, f := range files {
		writeFile(t, filepath.Join(repo, f), text)
	}
	flat := extractDeps(t, repo)
	version := regexp.MustCompile(`version: (\S+) # renovate-pair`).FindStringSubmatch(text)
	sum := regexp.MustCompile(`checksums_sha256: ([0-9a-f]{64})`).FindStringSubmatch(text)
	if version == nil || sum == nil {
		t.Fatal("в дополнении нет пары version + checksums_sha256")
	}
	for _, f := range files {
		n := 0
		for _, e := range flat {
			if e.manager == "regex" && e.file == f {
				n++
				if e.CurrentValue != version[1] || e.CurrentDigest != sum[1] || e.Datasource != "github-release-attachments" {
					t.Errorf("%s: значение=%s digest=%s datasource=%s", f, e.CurrentValue, e.CurrentDigest, e.Datasource)
				}
			}
		}
		if n != 1 {
			t.Errorf("%s: извлечено %d зависимостей, ожидалась одна", f, n)
		}
	}
}

// Сухой прогон со старой парой buf: Renovate поднимает версию и хеш файла сумм вместе.
func TestRenovateToolsetDigestUpdate(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	copyFiles(t, filepath.Join(root, "internal", "fixtures", "testdata", "toolset-old-pair"), filepath.Join(repo, "toolset"), "manifest.yaml")
	flat := lookupDeps(t, repo)
	for _, e := range flat {
		if e.manager != "regex" || e.file != "toolset/manifest.yaml" || e.DepName != "bufbuild/buf" {
			continue
		}
		if len(e.Updates) == 0 {
			t.Fatalf("обновление buf не найдено: %+v", e.dep)
		}
		u := e.Updates[0]
		if u.NewValue == "v1.74.0" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(u.NewDigest) || u.NewDigest == e.CurrentDigest {
			t.Errorf("версия %s, хеш %s не обновились вместе", u.NewValue, u.NewDigest)
		}
		// Для известной версии хеш файла sha256.txt проверен вручную 2026-12-19.
		if u.NewValue == "v1.76.0" && !strings.HasPrefix(u.NewDigest, "48e212bf9472") {
			t.Errorf("v1.76.0: хеш %s, ожидался 48e212bf9472…", u.NewDigest)
		}
		return
	}
	t.Fatalf("buf не извлечён: %+v", flat)
}

// Сухой прогон со старой парой Task в компоненте: Renovate находит выпуск по тегу (версия с префиксом v,
// иначе GET releases/tags/<версия> отвечает 404 и в панели — «lookupUpdates error») и поднимает версию
// и sha256 архива вместе. Версия текущего шаблона тоже ищется без ошибки.
func TestRenovateTaskLookup(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	copyFiles(t, filepath.Join(root, "internal", "fixtures", "testdata", "task-old-pair"), filepath.Join(repo, "templates"), "go-library.yml")
	copyFiles(t, filepath.Join(root, "templates"), filepath.Join(repo, "templates", "current"), "go-library.yml")
	flat, problems := lookupDepsProblems(t, repo)
	for _, p := range problems {
		t.Errorf("проблема Renovate: %s", p)
	}
	seen := map[string]bool{}
	for _, e := range flat {
		if e.manager != "regex" || e.DepName != "go-task/task" {
			continue
		}
		seen[e.file] = true
		if !strings.HasPrefix(e.CurrentValue, "v") {
			t.Errorf("%s: версия Task %q без префикса v: поиск выпуска по тегу не пройдёт", e.file, e.CurrentValue)
		}
		if e.file != "templates/go-library.yml" {
			continue
		}
		if len(e.Updates) == 0 {
			t.Fatalf("обновление Task не найдено: %+v", e.dep)
		}
		u := e.Updates[0]
		if !strings.HasPrefix(u.NewValue, "v") || u.NewValue == "v3.50.0" ||
			!regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(u.NewDigest) || u.NewDigest == e.CurrentDigest {
			t.Errorf("версия %s, хеш %s не обновились вместе", u.NewValue, u.NewDigest)
		}
		// Для известной версии хеш архива из task_checksums.txt проверен вручную 2026-12-20.
		if u.NewValue == "v3.55.0" && u.NewDigest != "82ed42072d958476ee5da1619366bcc6bff06cc567eb1403e83be3b03a21dd03" {
			t.Errorf("v3.55.0: хеш %s, ожидался 82ed4207…", u.NewDigest)
		}
	}
	for _, f := range []string{"templates/go-library.yml", "templates/current/go-library.yml"} {
		if !seen[f] {
			t.Errorf("%s: пара Task не извлечена", f)
		}
	}
}

// Отрицательный случай: строка между version и checksums_sha256 ломает пару, и расхождение видно по счётчикам.
func TestRenovateToolsetPairBroken(t *testing.T) {
	root := repoRoot(t)
	repo := filepath.Join(t.TempDir(), "repo")
	text := readFile(t, filepath.Join(root, "internal", "fixtures", "testdata", "toolset-old-pair", "manifest.yaml"))
	broken := strings.Replace(text, "\n    checksums_sha256:", "\n    repo_note: x\n    checksums_sha256:", 1)
	if broken == text {
		t.Fatal("фикстура не содержит checksums_sha256")
	}
	writeFile(t, filepath.Join(repo, "toolset/manifest.yaml"), broken)
	flat := extractDeps(t, repo)
	got := map[string]int{}
	for _, e := range flat {
		if e.manager == "regex" {
			got[e.file]++
		}
	}
	files := []string{"toolset/manifest.yaml"}
	if len(regexCountMismatches(files, map[string]string{files[0]: broken}, got)) != 1 {
		t.Errorf("разорванная пара не обнаружена: извлечено %d", got[files[0]])
	}
}

// Отрицательный случай: запись из исходников принимает только datasource=go; аннотация с другим datasource
// не извлекается, и расхождение видно по счётчикам.
func TestRenovateToolsetSourceOnlyGoDatasource(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	text := "tools:\n  - name: x\n    version: v1.0.0 # renovate: datasource=github-releases depName=o/x\n    go_package: example.com/x\n"
	writeFile(t, filepath.Join(repo, "toolset/manifest.yaml"), text)
	got := map[string]int{}
	for _, e := range extractDeps(t, repo) {
		if e.manager == "regex" {
			got[e.file]++
		}
	}
	files := []string{"toolset/manifest.yaml"}
	if len(regexCountMismatches(files, map[string]string{files[0]: text}, got)) != 1 {
		t.Errorf("аннотация с datasource не go извлечена: %d", got[files[0]])
	}
}
