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

	// Все datasource-ы из аннотаций taskfiles/*.yml.
	has("regex", "taskfiles/go.yml", "golangci/golangci-lint", "v2.16.0", "github-releases")
	has("regex", "taskfiles/go.yml", "gotest.tools/gotestsum", "v1.13.0", "go")
	has("regex", "taskfiles/go.yml", "golang.org/x/vuln", "v1.11.0", "go")
	has("regex", "taskfiles/service.yml", "github.com/google/ko", "v0.19.2", "go")
	has("regex", "taskfiles/service.yml", "github.com/bufbuild/buf", "v1.76.0", "go")
	has("regex", "taskfiles/service.yml", "github.com/fe3dback/go-arch-lint", "v1.19.3", "go")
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
		{"postUpdateOptions содержит gomodTidy", strings.Contains(strings.Join(def.PostUpdateOptions, ","), "gomodTidy")},
		{"go-task/task: версия из тега без префикса v (extractVersion)", any(def, func(r rule) bool {
			return eq(r.MatchPackageNames, "go-task/task") && r.ExtractVersion == `^v(?<version>\d+\.\d+\.\d+)$`
		}) > 0},
	}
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
