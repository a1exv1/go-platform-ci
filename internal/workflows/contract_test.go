package workflows

// Статический контракт симметрии адаптеров: GitHub (.github/workflows) и GitLab (templates/)
// запускают одни и те же задачи Taskfile и принимают одни и те же входы; каждое расхождение
// записано в adapterExceptions с причиной и перенесено в таблицу README «Перенос проекта
// между GitHub и GitLab».

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// exception — осознанное расхождение адаптеров пары Pair на стороне Side.
//   - Kind "task": задача Taskfile, которую вызывает только сторона Side;
//   - Kind "input": вход, который есть только на стороне Side;
//   - Kind "step": расхождение устройства (не задача и не вход); Marker — подстрока файла стороны
//     Side, подтверждающая, что оно ещё есть (по умолчанию Name).
type exception struct {
	Pair   string
	Kind   string
	Name   string
	Side   string
	Reason string
	Marker string
}

const (
	github = "github"
	gitlab = "gitlab"
)

// adapterExceptions — единственный перечень расхождений адаптеров. Лишняя запись — ошибка теста.
var adapterExceptions = []exception{
	{
		Pair: "go-library", Kind: "task", Name: "has-integration", Side: github,
		Reason: "GitLab проверяет наличие интеграционных тестов правилом rules:exists, задача не нужна",
	},
	{
		Pair: "go-library", Kind: "task", Name: "repo-visibility", Side: github,
		Reason: "видимость нужна только для выбора, загружать ли SARIF на GitHub; GitLab показывает Code Quality в MR " +
			"любого проекта и сам знает видимость (CI_PROJECT_VISIBILITY)",
	},
	{
		Pair: "go-library", Kind: "input", Name: "task-version", Side: github,
		Reason: "на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива",
	},
	{
		Pair: "go-library", Kind: "input", Name: "stage", Side: gitlab,
		Reason: "стадии — понятие GitLab; в GitHub порядок задан needs",
	},
	{
		Pair: "go-service", Kind: "task", Name: "registry-login", Side: gitlab,
		Reason: "на GitHub вход в реестр — готовое действие docker/login-action: токен не проходит через CLI",
	},
	{
		Pair: "go-service", Kind: "step", Name: "docker/login-action", Side: github,
		Reason: "вход в ghcr.io готовым действием GitHub вместо task registry-login",
	},
	{
		Pair: "go-service", Kind: "step", Name: "ko-image", Side: gitlab, Marker: "ko-image:",
		Reason: "задача сборки образа на GitLab называется ko-image: image — зарезервированное слово GitLab CI",
	},
	{
		Pair: "go-service", Kind: "input", Name: "task-version", Side: github,
		Reason: "на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива",
	},
	{
		Pair: "go-service", Kind: "input", Name: "stage", Side: gitlab,
		Reason: "стадии — понятие GitLab; в GitHub порядок задан needs",
	},
	{
		Pair: "go-service", Kind: "input", Name: "stage-publish", Side: gitlab,
		Reason: "стадия публикации образа — понятие GitLab; в GitHub порядок задан needs",
	},
	{
		Pair: "release", Kind: "step", Name: "gh workflow run", Side: github,
		Reason: "запуск workflow на новом теге: push тега от GITHUB_TOKEN запусков не создаёт, а пайплайн тега на GitLab запускается сам",
	},
	{
		Pair: "release", Kind: "step", Name: "release", Side: gitlab, Marker: "\nrelease:",
		Reason: "на GitLab выпуск — одна ручная задача release (обе задачи Taskfile внутри), на GitHub — задачи check и publish",
	},
	{
		Pair: "release", Kind: "input", Name: "version", Side: github,
		Reason: "на GitLab версия — переменная VERSION, вводится при запуске ручной задачи",
	},
	{
		Pair: "release", Kind: "input", Name: "ci-workflow", Side: github,
		Reason: "проверка CI на коммите — только GitHub; на GitLab проверки — стадии этого же пайплайна",
	},
	{
		Pair: "release", Kind: "input", Name: "environment", Side: github,
		Reason: "окружение с защитой и секретами — понятие GitHub; на GitLab защищены ветка main и теги v*",
	},
	{
		Pair: "release", Kind: "input", Name: "dispatch-workflow", Side: github,
		Reason: "запуск workflow на теге — только GitHub; пайплайн тега на GitLab запускается сам",
	},
	{
		Pair: "release", Kind: "input", Name: "task-version", Side: github,
		Reason: "на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива",
	},
	{
		Pair: "release", Kind: "input", Name: "second-ci-url", Side: github,
		Reason: "служебный вход, только выпуск самого ci (второй репозиторий CI)",
	},
	{
		Pair: "release", Kind: "input", Name: "skip-second-ci", Side: github,
		Reason: "служебный вход, только выпуск самого ci (второй репозиторий CI)",
	},
	{
		Pair: "release", Kind: "input", Name: "assets-task", Side: github,
		Reason: "вложения выпуска (бинарники) публикуются только на GitHub Releases: forge GitLab с вложениями " +
			"возвращает ошибку, бинарники platform-ci берутся только с GitHub. Снять, когда появится первый " +
			"проект на GitLab с бинарниками: пакетный реестр, релиз со ссылками и вход assets-task в templates/release.yml",
	},
	{
		Pair: "platform-upgrade", Kind: "input", Name: "task-version", Side: github,
		Reason: "на GitLab версия Task — переменная PLATFORM_CI_TASK_VERSION скрытой задачи с хешем архива",
	},
	{
		Pair: "platform-upgrade", Kind: "input", Name: "stage", Side: gitlab,
		Reason: "стадии — понятие GitLab; в GitHub порядок задан needs",
	},
}

func excepted(pair, kind, name, side string) bool {
	return slices.ContainsFunc(adapterExceptions, func(e exception) bool {
		return e.Pair == pair && e.Kind == kind && e.Name == name && e.Side == side
	})
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var taskRe = regexp.MustCompile(`^task\s+(?:--trusted-hosts\s+"[^"]*"\s+)?([a-z][a-z0-9-]*)`)

func taskName(cmd string) (string, bool) {
	m := taskRe.FindStringSubmatch(strings.TrimSpace(cmd))
	if m == nil {
		return "", false
	}
	return m[1], true
}

func githubTasks(w workflow) map[string]bool {
	out := map[string]bool{}
	for _, j := range w.Jobs {
		for _, s := range j.Steps {
			if n, ok := taskName(s.Run); ok {
				out[n] = true
			}
		}
	}
	return out
}

func gitlabTasks(c component) map[string]bool {
	out := map[string]bool{}
	for _, v := range c.Body {
		job, ok := v.(map[string]any)
		if !ok {
			continue
		}
		for _, sk := range scriptKeys {
			for _, l := range scriptLines(c.Body, job, sk, 0) {
				if n, ok := taskName(l); ok {
					out[n] = true
				}
			}
		}
	}
	return out
}

// diffSets — элементы a, которых нет в b (по порядку).
func diffSets(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// symmetry сверяет множества двух сторон пары с перечнем расхождений; kind — "task" или "input".
func symmetry(pair, kind string, gh, gl map[string]bool) []string {
	var errs []string
	for _, n := range diffSets(gh, gl) {
		if !excepted(pair, kind, n, github) {
			errs = append(errs, fmt.Sprintf("%s: %s %q есть только в GitHub — выровняйте или добавьте в adapterExceptions", pair, kind, n))
		}
	}
	for _, n := range diffSets(gl, gh) {
		if !excepted(pair, kind, n, gitlab) {
			errs = append(errs, fmt.Sprintf("%s: %s %q есть только в GitLab — выровняйте или добавьте в adapterExceptions", pair, kind, n))
		}
	}
	for _, e := range adapterExceptions {
		if e.Pair != pair || e.Kind != kind {
			continue
		}
		own, other := gh, gl
		if e.Side == gitlab {
			own, other = gl, gh
		}
		if !own[e.Name] || other[e.Name] {
			errs = append(errs, fmt.Sprintf("%s: лишняя запись в adapterExceptions: %s %q (сторона %s) не расходится", pair, kind, e.Name, e.Side))
		}
	}
	return errs
}

func TestAdapterTaskSets(t *testing.T) {
	gh := load(t)
	gl := loadComponents(t)
	for _, p := range components {
		g1, g2 := githubTasks(gh[p+".yml"]), gitlabTasks(gl[p])
		if len(g1) == 0 || len(g2) == 0 {
			t.Errorf("%s: не найдено ни одной задачи (github %d, gitlab %d) — тест ничего не видит", p, len(g1), len(g2))
		}
		for _, e := range symmetry(p, "task", g1, g2) {
			t.Error(e)
		}
	}
}

func TestAdapterInputs(t *testing.T) {
	gh := load(t)
	gl := loadComponents(t)
	for _, p := range components {
		g1, g2 := map[string]bool{}, map[string]bool{}
		for k := range gh[p+".yml"].On.WorkflowCall.Inputs {
			g1[k] = true
		}
		for k := range gl[p].Inputs {
			g2[k] = true
		}
		if len(g1) == 0 || len(g2) == 0 {
			t.Errorf("%s: не найдено ни одного входа (github %d, gitlab %d) — тест ничего не видит", p, len(g1), len(g2))
		}
		for _, e := range symmetry(p, "input", g1, g2) {
			t.Error(e)
		}
	}
}

// TestAdapterSteps — записи Kind "step" подтверждаются файлом своей стороны.
func TestAdapterSteps(t *testing.T) {
	for _, e := range adapterExceptions {
		if e.Kind != "step" {
			continue
		}
		file := ".github/workflows/" + e.Pair + ".yml"
		if e.Side == gitlab {
			file = "templates/" + e.Pair + ".yml"
		}
		marker := e.Marker
		if marker == "" {
			marker = e.Name
		}
		if !strings.Contains(readRepoFile(t, file), marker) {
			t.Errorf("лишняя запись в adapterExceptions: %s не содержит %q", file, marker)
		}
	}
	for _, e := range adapterExceptions {
		if !slices.Contains([]string{"task", "input", "step"}, e.Kind) || !slices.Contains([]string{github, gitlab}, e.Side) ||
			!slices.Contains(components, e.Pair) || e.Reason == "" {
			t.Errorf("некорректная запись adapterExceptions: %+v", e)
		}
	}
}

// Таблица README «Перенос проекта между GitHub и GitLab» содержит ровно расхождения из перечня.
func TestAdapterExceptionsInREADME(t *testing.T) {
	text := readRepoFile(t, "README.md")
	const head = "## Перенос проекта между GitHub и GitLab"
	i := strings.Index(text, head)
	if i < 0 {
		t.Fatalf("в README нет раздела %q", head)
	}
	section := text[i+len(head):]
	if j := strings.Index(section, "\n## "); j >= 0 {
		section = section[:j]
	}
	var got []string
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != 4 {
			t.Errorf("строка таблицы должна иметь 4 столбца: %q", line)
			continue
		}
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		if cells[0] == "Пара" || strings.HasPrefix(cells[0], "---") || strings.HasPrefix(cells[0], ":--") {
			continue
		}
		got = append(got, strings.Join(cells, "|"))
	}
	var want []string
	for _, e := range adapterExceptions {
		want = append(want, strings.Join([]string{e.Pair, e.Name, e.Side, e.Reason}, "|"))
	}
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("таблица README расходится с adapterExceptions.\nREADME:\n%s\nперечень:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

var envRe = regexp.MustCompile(`(?m)^\s+(GO_OLDSTABLE|GO_STABLE):\s*"([^"]+)"`)

// Версии инструментов в двух адаптерах совпадают; Renovate поднимает их парами.
func TestToolVersionsMatch(t *testing.T) {
	gl := loadComponents(t)
	gh := load(t)

	env := map[string]string{}
	for _, f := range []string{"go-library", "go-service"} {
		for _, m := range envRe.FindAllStringSubmatch(readRepoFile(t, ".github/workflows/"+f+".yml"), -1) {
			if old, ok := env[m[1]]; ok && old != m[2] {
				t.Errorf("%s: %s=%s расходится с %s", f, m[1], m[2], old)
			}
			env[m[1]] = m[2]
		}
	}
	if env["GO_OLDSTABLE"] == "" || env["GO_STABLE"] == "" {
		t.Fatalf("не найдены GO_OLDSTABLE/GO_STABLE в workflows: %v", env)
	}

	wantMatrix := []any{env["GO_OLDSTABLE"], env["GO_STABLE"]}
	for _, p := range []string{"go-library", "go-service"} {
		if got, _ := gl[p].Inputs["go-versions"]["default"].([]any); !slices.Equal(got, wantMatrix) {
			t.Errorf("%s.yml: go-versions по умолчанию %v, в workflow GO_OLDSTABLE/GO_STABLE %v", p, got, wantMatrix)
		}
	}
	for _, p := range components {
		if got := gl[p].Inputs["go-version"]["default"]; got != env["GO_STABLE"] {
			t.Errorf("%s.yml: go-version по умолчанию %v, в workflow GO_STABLE %s", p, got, env["GO_STABLE"])
		}
	}

	// task-version: все workflows и PLATFORM_CI_TASK_VERSION всех компонентов — одна версия; в компонентах
	// с префиксом v (тег выпуска: по нему Renovate ищет выпуск для пары с sha256), во входе workflow — без него.
	taskVersion := ""
	for _, p := range components {
		tv, ok := gh[p+".yml"].On.WorkflowCall.Inputs["task-version"].(map[string]any)
		if !ok {
			t.Fatalf(".github/workflows/%s.yml: нет входа task-version", p)
		}
		v, _ := tv["default"].(string)
		if taskVersion == "" {
			taskVersion = v
		}
		if v == "" || v != taskVersion {
			t.Errorf("%s.yml: task-version по умолчанию %q, ожидалось %q", p, v, taskVersion)
		}
		hidden, ok := gl[p].Body[".platform-ci-go"].(map[string]any)
		if !ok {
			t.Fatalf("templates/%s.yml: нет .platform-ci-go", p)
		}
		vars, ok := hidden["variables"].(map[string]any)
		if !ok {
			t.Fatalf("templates/%s.yml: нет .platform-ci-go.variables", p)
		}
		if vars["PLATFORM_CI_TASK_VERSION"] != "v"+taskVersion {
			t.Errorf("templates/%s.yml: PLATFORM_CI_TASK_VERSION %v, в workflow task-version %q", p, vars["PLATFORM_CI_TASK_VERSION"], taskVersion)
		}
	}

	// Версии инструментов живут только в манифесте platform-ci (toolset/manifest.yaml): переменных
	// *_VERSION инструментов нет ни в taskfiles, ни в адаптерах.
	toolVersion := regexp.MustCompile(`(?m)^\s*(KO|BUF|GO_ARCH_LINT|GOTESTSUM|GOVULNCHECK|GOLANGCI_LINT|ACTIONLINT)_VERSION:`)
	for _, g := range []string{"../../taskfiles/*.yml", "../../templates/*.yml", "../../.github/workflows/*.yml", "../../Taskfile.yml"} {
		files, _ := filepath.Glob(g)
		for _, f := range files {
			b, _ := os.ReadFile(f)
			if m := toolVersion.Find(b); m != nil {
				t.Errorf("%s: переменная версии инструмента %q — версии только в манифесте toolset/manifest.yaml", f, strings.TrimSpace(string(m)))
			}
		}
	}

	// Образ dind один во всех компонентах.
	dind := map[string]bool{}
	for _, p := range components {
		for _, m := range regexp.MustCompile(`docker:[\w.]+-dind`).FindAllString(gl[p].Raw, -1) {
			dind[m] = true
		}
	}
	if len(dind) != 1 {
		t.Errorf("образы dind в компонентах: %v, ожидался один", dind)
	}
}

// Правило публикации образа: на GitLab image-publish и отрицание в ko-image — одно и то же
// выражение; оно повторяет правило GitHub (push|web|api = push и workflow_dispatch, main и теги v*).
func TestPublishRuleSymmetry(t *testing.T) {
	body := loadComponents(t)["go-service"].Body
	ruleIf := func(job string, when string) string {
		j, _ := body["$[[ inputs.artifact-prefix ]]"+job].(map[string]any)
		rules, _ := j["rules"].([]any)
		for _, r := range rules {
			m, _ := r.(map[string]any)
			if m["when"] == when {
				if s, _ := m["if"].(string); strings.Contains(s, "publish") {
					return s
				}
			}
		}
		return ""
	}
	pub := ruleIf("image-publish", "on_success")
	neg := ruleIf("ko-image", "never")
	if pub == "" || neg == "" {
		t.Fatalf("не найдены правила публикации: image-publish %q, ko-image %q", pub, neg)
	}
	if pub != neg {
		t.Errorf("правило image-publish и отрицание в ko-image различаются:\n%s\n%s", pub, neg)
	}
	for _, want := range []string{"push|web|api", "main", "^v"} {
		if !strings.Contains(pub, want) {
			t.Errorf("в правиле публикации нет %q: %s", want, pub)
		}
	}
	// GitHub: image-publish — условие публикации, image — его отрицание; оба в jobs go-service.yml.
	jobs := load(t)["go-service.yml"].Jobs
	for _, want := range []string{"github.event_name == 'push'", "github.event_name == 'workflow_dispatch'", "refs/heads/main", "refs/tags/v"} {
		for _, jn := range []string{"image", "image-publish"} {
			if !strings.Contains(jobs[jn].If, want) {
				t.Errorf("go-service.yml: в if задачи %s нет %q: %s", jn, want, jobs[jn].If)
			}
		}
	}
	if jobs["image"].If == "" || !strings.Contains(jobs["image"].If, "!(inputs.publish") {
		t.Errorf("go-service.yml: if задачи image должен отрицать условие публикации: %s", jobs["image"].If)
	}
}

// README описывает правило публикации образа на GitLab теми же условиями, что выражение rules
// компонента: источники пайплайна, ветка и префикс тега.
func TestPublishRuleMatchesREADME(t *testing.T) {
	body := loadComponents(t)["go-service"].Body
	job, _ := body["$[[ inputs.artifact-prefix ]]image-publish"].(map[string]any)
	rules, _ := job["rules"].([]any)
	var rule string
	for _, r := range rules {
		m, _ := r.(map[string]any)
		if s, _ := m["if"].(string); m["when"] == "on_success" && strings.Contains(s, "publish") {
			rule = s
		}
	}
	if rule == "" {
		t.Fatal("в image-publish нет правила публикации")
	}
	sources := regexp.MustCompile(`\^\(([a-z|]+)\)\$`).FindStringSubmatch(rule)
	branch := regexp.MustCompile(`\$CI_COMMIT_BRANCH == "([^"]+)"`).FindStringSubmatch(rule)
	tag := regexp.MustCompile(`\$CI_COMMIT_TAG =~ /\^(\w+)/`).FindStringSubmatch(rule)
	if sources == nil || branch == nil || tag == nil {
		t.Fatalf("не удалось разобрать правило публикации: %s", rule)
	}

	text := readRepoFile(t, "README.md")
	const head = "Правило публикации образа (`image-publish`"
	i := strings.Index(text, head)
	if i < 0 {
		t.Fatalf("в README нет абзаца %q…", head)
	}
	para := text[i:]
	if j := strings.Index(para, "\n\n"); j >= 0 {
		para = para[:j]
	}
	var want []string
	for _, src := range strings.Split(sources[1], "|") {
		want = append(want, "`"+src+"`")
	}
	want = append(want, "`"+branch[1]+"`", "`"+tag[1]+"*`", "`publish`")
	for _, w := range want {
		if !strings.Contains(para, w) {
			t.Errorf("в абзаце README о правиле публикации нет %s (правило: %s)\nабзац: %s", w, rule, para)
		}
	}
}
