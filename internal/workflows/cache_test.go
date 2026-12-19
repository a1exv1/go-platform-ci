package workflows

// Кеш на задачу в обоих адаптерах: ключ своей задачи без общего запасного ключа, запись только
// на ветке по умолчанию (в PR и MR — только чтение). У задач с токеном на запись (выпуск,
// публикация, открытие PR/MR) и у upgrade кеша нет.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// defaultBranchCond — условие записи кеша на GitHub: ref — ветка репозитория по умолчанию.
const defaultBranchCond = "github.ref == format('refs/heads/{0}', github.event.repository.default_branch)"

// noCacheJobs — задачи GitHub без кеша (файл → задачи; "*" — все задачи файла): задачи с токеном на
// запись (выпуск, публикация, открытие PR) и platform-upgrade.
var noCacheJobs = map[string][]string{
	"release.yml":          {"*"},
	"go-service.yml":       {"image-publish"},
	"platform-upgrade.yml": {"*"},
}

func noCacheJob(file, job string) bool {
	for _, j := range noCacheJobs[file] {
		if j == "*" || j == job {
			return true
		}
	}
	return false
}

func withString(s step, key string) string {
	v, _ := s.With[key].(string)
	return v
}

func actionName(uses string) string {
	name, _, _ := strings.Cut(uses, "@")
	return name
}

// cacheErrors — нарушения правила кеша в одном workflow GitHub. prefix — начало ключа перед
// именем задачи (у reusable workflows — служебный префикс артефактов вызова).
func cacheErrors(name string, w workflow, prefix string) []string {
	var errs []string
	jobs := make([]string, 0, len(w.Jobs))
	for jn := range w.Jobs {
		jobs = append(jobs, jn)
	}
	sort.Strings(jobs)
	for _, jn := range jobs {
		j := w.Jobs[jn]
		restores := map[string]step{}
		for _, s := range j.Steps {
			switch actionName(s.Uses) {
			case "actions/setup-go":
				if c, ok := s.With["cache"]; !ok || c != false {
					errs = append(errs, fmt.Sprintf("%s: задача %s: actions/setup-go без cache: false (кеш — шагами actions/cache/restore и save)", name, jn))
				}
			case "actions/cache":
				errs = append(errs, fmt.Sprintf("%s: задача %s: actions/cache пишет кеш в любом ref — нужны actions/cache/restore и actions/cache/save", name, jn))
			case "actions/cache/restore", "actions/cache/save":
				if noCacheJob(name, jn) {
					errs = append(errs, fmt.Sprintf("%s: задача %s: у задачи с токеном на запись или platform-upgrade кеша нет (%s)", name, jn, s.Uses))
				}
			}
			if actionName(s.Uses) == "actions/cache/restore" {
				if s.ID == "" {
					errs = append(errs, fmt.Sprintf("%s: задача %s: у actions/cache/restore нет id (ключ записи берётся из его выхода)", name, jn))
				}
				restores[s.ID] = s
				want := prefix + jn + "-"
				if key := withString(s, "key"); !strings.HasPrefix(key, want) {
					errs = append(errs, fmt.Sprintf("%s: задача %s: ключ кеша %q не начинается с %q", name, jn, key, want))
				}
				for _, rk := range strings.Split(strings.TrimSpace(withString(s, "restore-keys")), "\n") {
					if rk = strings.TrimSpace(rk); rk != "" && !strings.HasPrefix(rk, want) {
						errs = append(errs, fmt.Sprintf("%s: задача %s: restore-keys %q — чужой ключ (ожидается начало %q)", name, jn, rk, want))
					}
				}
			}
		}
		for _, s := range j.Steps {
			if actionName(s.Uses) != "actions/cache/save" {
				continue
			}
			if !strings.Contains(s.If, defaultBranchCond) || strings.Contains(s.If, "||") {
				errs = append(errs, fmt.Sprintf("%s: задача %s: actions/cache/save без условия %q: %q", name, jn, defaultBranchCond, s.If))
			}
			key := withString(s, "key")
			id := strings.TrimSuffix(strings.TrimPrefix(key, "${{ steps."), ".outputs.cache-primary-key }}")
			if _, ok := restores[id]; !ok || id == key {
				errs = append(errs, fmt.Sprintf("%s: задача %s: ключ записи %q — не выход cache-primary-key шага restore этой задачи", name, jn, key))
			}
		}
	}
	return errs
}

// TestGitHubCachePerJob: у каждой задачи с кешем ключ начинается с имени задачи, restore-keys — только
// её же, запись — только с условием на ветку по умолчанию; у release.yml, image-publish и platform-upgrade.yml кеша нет.
func TestGitHubCachePerJob(t *testing.T) {
	all := load(t)
	saves := 0
	for _, name := range sortedNames(all) {
		w := all[name]
		prefix := ""
		if reusable(w) {
			prefix = "${{ inputs.artifact-prefix }}"
		}
		for _, e := range cacheErrors(name, w, prefix) {
			t.Error(e)
		}
		for _, j := range w.Jobs {
			for _, s := range j.Steps {
				if actionName(s.Uses) == "actions/cache/save" {
					saves++
				}
			}
		}
	}
	if saves == 0 {
		t.Fatal("нет ни одного actions/cache/save — тест ничего не видит")
	}
	for file := range noCacheJobs {
		if _, ok := all[file]; !ok {
			t.Errorf("noCacheJobs: нет %s", file)
		}
	}
	if _, ok := all["go-service.yml"].Jobs["image-publish"]; !ok {
		t.Error("go-service.yml: нет задачи image-publish (noCacheJobs устарел)")
	}
}

// Отрицательные и положительные случаи на встроенном YAML.
func TestGitHubCachePerJobFixtures(t *testing.T) {
	const src = `
on: {workflow_call: {}}
jobs:
  good:
    steps:
      - uses: actions/setup-go@x
        with: {cache: false}
      - id: c
        uses: actions/cache/restore@x
        with:
          key: P-good-Linux-${{ hashFiles('**/go.sum') }}
          restore-keys: |
            P-good-Linux-
      - if: github.ref == format('refs/heads/{0}', github.event.repository.default_branch) && steps.c.outputs.cache-hit != 'true'
        uses: actions/cache/save@x
        with: {key: "${{ steps.c.outputs.cache-primary-key }}"}
  bad:
    steps:
      - uses: actions/setup-go@x
      - uses: actions/cache@x
      - id: c
        uses: actions/cache/restore@x
        with:
          key: P-other-Linux-1
          restore-keys: |
            P-bad-Linux-
            go-
      - uses: actions/cache/save@x
        with: {key: "${{ steps.c.outputs.cache-primary-key }}"}
      - if: github.ref == format('refs/heads/{0}', github.event.repository.default_branch) || true
        uses: actions/cache/save@x
        with: {key: "P-bad-1"}
`
	var w struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yamlUnmarshal(src, &w); err != nil {
		t.Fatal(err)
	}
	errs := cacheErrors("fixture.yml", workflow{Jobs: w.Jobs}, "P-")
	got := strings.Join(errs, "\n")
	for _, want := range []string{
		"задача bad: actions/setup-go без cache: false",
		"задача bad: actions/cache пишет кеш в любом ref",
		`задача bad: ключ кеша "P-other-Linux-1" не начинается с "P-bad-"`,
		`задача bad: restore-keys "go-" — чужой ключ`,
		"задача bad: actions/cache/save без условия",
		`задача bad: ключ записи "P-bad-1"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	if strings.Contains(got, "задача good") {
		t.Errorf("ложное срабатывание на good:\n%s", got)
	}
	if n := strings.Count(got, "actions/cache/save без условия"); n != 2 {
		t.Errorf("save без условия: %d, want 2:\n%s", n, got)
	}
	errs = cacheErrors("release.yml", workflow{Jobs: map[string]job{"good": w.Jobs["good"]}}, "P-")
	if !strings.Contains(strings.Join(errs, "\n"), "кеша нет") {
		t.Errorf("кеш в release.yml не найден: %v", errs)
	}
}

// gitlabCachePolicyVar — переменная политики кеша задач Go на GitLab.
const gitlabCachePolicyVar = "PLATFORM_CI_CACHE_POLICY"

// gitlabNoCacheJobs — задачи GitLab без кеша (cache: []): задачи с токеном на запись (выпуск,
// публикация, открытие MR) и upgrade (ключ тела компонента).
var gitlabNoCacheJobs = map[string][]string{
	"go-service":       {"$[[ inputs.artifact-prefix ]]image-publish"},
	"release":          {"release"},
	"platform-upgrade": {"upgrade"},
}

// extendsChain — имена задачи и её предков по extends (одна строка) внутри тела, от задачи вверх.
func extendsChain(body map[string]any, name string) []string {
	var out []string
	for i := 0; name != "" && i < 10; i++ {
		job, ok := body[name].(map[string]any)
		if !ok {
			break
		}
		out = append(out, name)
		name, _ = job["extends"].(string)
	}
	return out
}

// inherited — значение ключа key ближайшей к задаче записи цепочки extends, кроме имён skip.
func inherited(body map[string]any, chain []string, key, skip string) (any, bool) {
	for _, n := range chain {
		if n == skip {
			continue
		}
		if v, ok := body[n].(map[string]any)[key]; ok {
			return v, true
		}
	}
	return nil, false
}

// gitlabCacheErrors — нарушения правила кеша в задачах тела конфигурации GitLab: задача на
// .platform-ci-go не переопределяет cache, а её rules содержат правило ветки по умолчанию с
// PLATFORM_CI_CACHE_POLICY: pull-push (и только его); задачи из noCache — с cache: [].
func gitlabCacheErrors(name string, body map[string]any, noCache []string) []string {
	var errs []string
	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, jn := range keys {
		if strings.HasPrefix(jn, ".") || reservedKeys[jn] {
			continue
		}
		chain := extendsChain(body, jn)
		cache, hasCache := inherited(body, chain, "cache", ".platform-ci-go")
		if slices.Contains(noCache, jn) {
			if l, ok := cache.([]any); !hasCache || !ok || len(l) != 0 {
				errs = append(errs, fmt.Sprintf("%s: задача %s: у задачи с токеном на запись или upgrade кеша нет (нужно cache: [])", name, jn))
			}
			continue
		}
		if !slices.Contains(chain, ".platform-ci-go") {
			continue
		}
		if hasCache {
			errs = append(errs, fmt.Sprintf("%s: задача %s: cache переопределён — кеш задаётся только в .platform-ci-go", name, jn))
			continue
		}
		rules, _ := inherited(body, chain, "rules", "")
		list, _ := rules.([]any)
		found := false
		for _, r := range list {
			m, _ := r.(map[string]any)
			vars, _ := m["variables"].(map[string]any)
			pol, ok := vars[gitlabCachePolicyVar]
			if !ok {
				continue
			}
			cond, _ := m["if"].(string)
			if pol != "pull-push" || !strings.Contains(cond, "$CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH") || strings.Contains(cond, "||") {
				errs = append(errs, fmt.Sprintf("%s: задача %s: %s=%v при if %q — pull-push только на ветке по умолчанию", name, jn, gitlabCachePolicyVar, pol, cond))
				continue
			}
			found = true
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: задача %s: в rules нет правила ветки по умолчанию с %s: pull-push — кеш задачи никогда не запишется", name, jn, gitlabCachePolicyVar))
		}
	}
	return errs
}

func yamlUnmarshal(src string, v any) error { return yaml.Unmarshal([]byte(src), v) }

// TestGitLabCachePerJob: кеш .platform-ci-go — на задачу (ключ — ровно $CI_JOB_NAME_SLUG, без
// go.sum: запасных ключей по префиксу у GitLab нет), политика — переменной (pull по умолчанию);
// каждая задача с этим кешем пишет его только правилом ветки по умолчанию; задачи из
// gitlabNoCacheJobs — без кеша. Корневой .gitlab-ci.yml — так же.
func TestGitLabCachePerJob(t *testing.T) {
	all := loadComponents(t)
	goJob, _ := all[components[0]].Body[".platform-ci-go"].(map[string]any)
	cache, _ := goJob["cache"].(map[string]any)
	if k := cache["key"]; k != "$CI_JOB_NAME_SLUG" {
		t.Errorf(".platform-ci-go: cache.key %v, want $CI_JOB_NAME_SLUG (имя задачи, в матрице — с версией Go)", k)
	}
	if _, ok := cache["fallback_keys"]; ok {
		t.Error(".platform-ci-go: fallback_keys — общий запасной ключ между задачами")
	}
	if p := cache["policy"]; p != "$"+gitlabCachePolicyVar {
		t.Errorf(".platform-ci-go: cache.policy %v, want $%s", p, gitlabCachePolicyVar)
	}
	vars, _ := goJob["variables"].(map[string]any)
	if v := vars[gitlabCachePolicyVar]; v != "pull" {
		t.Errorf(".platform-ci-go: %s по умолчанию %v, want pull", gitlabCachePolicyVar, v)
	}
	for _, n := range components {
		for _, e := range gitlabCacheErrors(n+".yml", all[n].Body, gitlabNoCacheJobs[n]) {
			t.Error(e)
		}
		for _, j := range gitlabNoCacheJobs[n] {
			if _, ok := all[n].Body[j]; !ok {
				t.Errorf("%s.yml: нет задачи %s (gitlabNoCacheJobs устарел)", n, j)
			}
		}
	}
	// Корневой .gitlab-ci.yml: свои задачи на .platform-ci-go компонентов и переопределение upgrade.
	var root map[string]any
	if err := yamlUnmarshal(readRepoFile(t, ".gitlab-ci.yml"), &root); err != nil {
		t.Fatal(err)
	}
	root[".platform-ci-go"] = goJob
	// upgrade в корне дополняет задачу компонента: ключи компонента, кроме переопределённых.
	if up, ok := root["upgrade"].(map[string]any); ok {
		comp, _ := all["platform-upgrade"].Body["upgrade"].(map[string]any)
		for k, v := range comp {
			if _, ok := up[k]; !ok {
				up[k] = v
			}
		}
	}
	for _, e := range gitlabCacheErrors(".gitlab-ci.yml", root, []string{"release-notes", "upgrade"}) {
		t.Error(e)
	}
}

// Отрицательные и положительные случаи на встроенном YAML.
func TestGitLabCachePerJobFixtures(t *testing.T) {
	const src = `
.platform-ci-go:
  cache: {policy: $PLATFORM_CI_CACHE_POLICY}
.base:
  extends: .platform-ci-go
  rules:
    - if: $CI_PIPELINE_SOURCE == "schedule"
      when: never
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      variables: {PLATFORM_CI_CACHE_POLICY: pull-push}
    - when: on_success
good:
  extends: .base
publish:
  extends: .base
  cache: []
norule:
  extends: .platform-ci-go
  rules:
    - when: on_success
anybranch:
  extends: .base
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH || $CI_PIPELINE_SOURCE == "merge_request_event"
      variables: {PLATFORM_CI_CACHE_POLICY: pull-push}
override:
  extends: .base
  cache: {policy: pull-push}
leak:
  extends: .base
other:
  script: [echo]
`
	var body map[string]any
	if err := yamlUnmarshal(src, &body); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(gitlabCacheErrors("fixture.yml", body, []string{"publish", "leak"}), "\n")
	for _, want := range []string{
		"задача norule: в rules нет правила ветки по умолчанию",
		"задача anybranch: PLATFORM_CI_CACHE_POLICY=pull-push при if",
		"задача override: cache переопределён",
		"задача leak: у задачи с токеном на запись или upgrade кеша нет",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("нет %q в:\n%s", want, got)
		}
	}
	for _, ok := range []string{"задача good", "задача publish", "задача other"} {
		if strings.Contains(got, ok) {
			t.Errorf("ложное срабатывание (%s):\n%s", ok, got)
		}
	}
}
