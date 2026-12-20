package lintconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

const platformPrefix = "github.com/a1exv1/go-platform-"

func build(t *testing.T, local, module string) ([]byte, []string, error) {
	t.Helper()
	var l []byte
	if local != "" {
		l = []byte(local)
	}
	return Build(Options{Local: l, ModulePath: module, PlatformPrefix: platformPrefix, Version: "v9.9.9"})
}

// rules — имена правил depguard в собранном конфиге.
func rules(t *testing.T, out []byte) []string {
	t.Helper()
	var cfg struct {
		Linters struct {
			Enable   []string
			Settings struct {
				Depguard struct {
					Rules map[string]any
				}
			}
		}
		Formatters struct {
			Settings struct {
				Goimports struct {
					LocalPrefixes []string `yaml:"local-prefixes"`
				}
			}
		}
	}
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	var names []string
	for k := range cfg.Linters.Settings.Depguard.Rules {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

func TestBuildNoLocal(t *testing.T) {
	out, disabled, err := build(t, "", "example.com/svc")
	if err != nil || len(disabled) != 0 {
		t.Fatalf("err=%v disabled=%v", err, disabled)
	}
	if !strings.HasPrefix(string(out), "# Сгенерировано platform-ci lint-config v9.9.9") {
		t.Fatalf("заголовок: %q", strings.SplitN(string(out), "\n", 2)[0])
	}
	want := []string{"golden-config", "golden-di", "golden-grpc", "golden-logging", "hygiene"}
	if got := rules(t, out); !slices.Equal(got, want) {
		t.Fatalf("правила %v, want %v", got, want)
	}
	if !strings.Contains(string(out), `version: "2"`) {
		t.Fatal("нет version: \"2\"")
	}
}

func TestBuildLocalRule(t *testing.T) {
	out, _, err := build(t, "linters:\n  settings:\n    depguard:\n      rules:\n        local-x:\n          deny:\n            - pkg: example.com/bad\n              desc: нельзя\n", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	if got := rules(t, out); !slices.Contains(got, "local-x") || !slices.Contains(got, "golden-di") {
		t.Fatalf("правила %v", got)
	}
}

func TestBuildLocalListsAppend(t *testing.T) {
	out, _, err := build(t, "linters:\n  enable:\n    - misspell\n", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "- misspell") || !strings.Contains(s, "- wrapcheck") {
		t.Fatalf("списки не дописаны:\n%s", s)
	}
}

func TestNullRemovesGolden(t *testing.T) {
	out, disabled, err := build(t, "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n        hygiene: ~\n", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(disabled, []string{"golden-grpc", "hygiene"}) {
		t.Fatalf("disabled=%v", disabled)
	}
	if got := rules(t, out); slices.Contains(got, "golden-grpc") || slices.Contains(got, "hygiene") || !slices.Contains(got, "golden-di") {
		t.Fatalf("правила %v", got)
	}
	if strings.Contains(string(out), "null") {
		t.Fatalf("null попал в результат:\n%s", out)
	}
}

// Все правила отключены: depguard без правил по умолчанию разрешает только stdlib,
// поэтому линтер выключается целиком.
func TestNullAllRulesDisablesDepguard(t *testing.T) {
	local := "linters:\n  settings:\n    depguard:\n      rules:\n"
	for _, r := range AllowedRules {
		local += "        " + r + ": null\n"
	}
	out, _, err := build(t, local, "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Linters struct {
			Enable   []string
			Settings map[string]any
		}
	}
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Linters.Settings["depguard"]; ok || slices.Contains(cfg.Linters.Enable, "depguard") {
		t.Fatalf("depguard остался:\n%s", out)
	}
}

func checkAllNames(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	for _, r := range AllowedRules {
		if !strings.Contains(err.Error(), r) {
			t.Errorf("в ошибке нет %q: %v", r, err)
		}
	}
}

func TestNullUnknownRule(t *testing.T) {
	_, _, err := build(t, "linters:\n  settings:\n    depguard:\n      rules:\n        golden-foo: null\n", "example.com/svc")
	checkAllNames(t, err)
	if !strings.Contains(err.Error(), "golden-foo") {
		t.Errorf("в ошибке нет ключа: %v", err)
	}
}

func TestNullOutsideRules(t *testing.T) {
	for _, local := range []string{
		"linters: null\n",
		"formatters:\n  enable: null\n",
		"linters:\n  enable:\n    - null\n",
		"linters:\n  settings:\n    depguard:\n      rules: null\n",
	} {
		_, _, err := build(t, local, "example.com/svc")
		checkAllNames(t, err)
	}
}

func TestPlatformModuleCannotDisable(t *testing.T) {
	_, _, err := build(t, "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n", "github.com/a1exv1/go-platform-core")
	if err == nil || !strings.Contains(err.Error(), "github.com/a1exv1/go-platform-core") {
		t.Fatalf("err = %v", err)
	}
}

func TestGoimportsPrefix(t *testing.T) {
	tests := []struct{ module, flag, want string }{
		{"github.com/a1exv1/go-platform-core", "", "github.com/a1exv1/go-platform"},
		{"example.com/svc", "", "example.com/svc"},
		{"example.com/svc", "example.com", "example.com"},
	}
	for _, tt := range tests {
		out, _, err := Build(Options{ModulePath: tt.module, PlatformPrefix: platformPrefix, GoimportsPrefix: tt.flag, Version: "v9.9.9"})
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Formatters struct {
				Settings struct {
					Goimports struct {
						LocalPrefixes []string `yaml:"local-prefixes"`
					}
				}
			}
		}
		if err := yaml.Unmarshal(out, &cfg); err != nil {
			t.Fatal(err)
		}
		if got := cfg.Formatters.Settings.Goimports.LocalPrefixes; !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s/%q: local-prefixes %v, want [%s]", tt.module, tt.flag, got, tt.want)
		}
	}
}

func TestBadLocalYAML(t *testing.T) {
	if _, _, err := build(t, "linters: [\n", "example.com/svc"); err == nil {
		t.Fatal("битый YAML: ожидалась ошибка")
	}
}

// Результат проходит golangci-lint config verify (если бинарник установлен в .bin/ корня).
func TestConfigVerify(t *testing.T) {
	bin, _ := filepath.Abs("../../.bin/golangci-lint")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("нет .bin/golangci-lint: проверяется в CI (интеграционные тесты)")
	}
	all := "linters:\n  settings:\n    depguard:\n      rules:\n"
	for _, r := range AllowedRules {
		all += "        " + r + ": null\n"
	}
	for _, local := range []string{"", "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n", all} {
		out, _, err := build(t, local, "example.com/svc")
		if err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(t.TempDir(), ".golangci.yml")
		if err := os.WriteFile(cfg, out, 0o644); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command(bin, "config", "verify", "--config", cfg).CombinedOutput(); err != nil {
			t.Fatalf("config verify: %v\n%s", err, b)
		}
	}
}

// Файлы с //go:build integration (интеграционные тесты платформы) линтуются: тег — в эталоне.
func TestBuildIntegrationTag(t *testing.T) {
	out, _, err := build(t, "", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Run struct {
			BuildTags []string `yaml:"build-tags"`
		}
	}
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Run.BuildTags, []string{"integration"}) {
		t.Fatalf("run.build-tags = %v, ожидалось [integration]", cfg.Run.BuildTags)
	}
}

// Профиль золотого пути: forbidigo запрещает глобальный http.DefaultServeMux и функции, которые на него
// опираются (net/http/pprof регистрирует на нём pprof в init).
func TestBuildForbidDefaultServeMux(t *testing.T) {
	out, _, err := build(t, "", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Linters struct {
			Enable   []string
			Settings struct {
				Forbidigo struct {
					AnalyzeTypes bool `yaml:"analyze-types"`
					Forbid       []struct {
						Pattern, Pkg, Msg string
					}
				}
			}
		}
	}
	if err := yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	f := cfg.Linters.Settings.Forbidigo
	if !slices.Contains(cfg.Linters.Enable, "forbidigo") || !f.AnalyzeTypes || len(f.Forbid) != 1 {
		t.Fatalf("forbidigo: enable=%v settings=%+v", cfg.Linters.Enable, f)
	}
	r := f.Forbid[0]
	if r.Pattern != `^http\.(DefaultServeMux|Handle|HandleFunc|ListenAndServe|ListenAndServeTLS)$` || r.Pkg != `^net/http$` ||
		!strings.Contains(r.Msg, "pprof") {
		t.Fatalf("правило forbidigo: %+v", r)
	}
}

const (
	platformRule = "linters:\n  settings:\n    depguard:\n      rules:\n        platform-x:\n          deny:\n            - pkg: example.com/p\n              desc: платформа\n"
	localRule    = "linters:\n  settings:\n    depguard:\n      rules:\n        local-y:\n          deny:\n            - pkg: example.com/l\n              desc: автор\n"
)

func buildLayers(t *testing.T, platform, local, module string) ([]byte, []string, error) {
	t.Helper()
	o := Options{ModulePath: module, PlatformPrefix: platformPrefix, Version: "v9.9.9"}
	if platform != "" {
		o.Platform = []byte(platform)
	}
	if local != "" {
		o.Local = []byte(local)
	}
	return Build(o)
}

// Слои: эталон → платформа → автор; правила всех трёх в результате, заголовок называет оба файла.
func TestBuildPlatformLayer(t *testing.T) {
	out, _, err := buildLayers(t, platformRule, localRule, "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	if got := rules(t, out); !slices.Contains(got, "platform-x") || !slices.Contains(got, "local-y") || !slices.Contains(got, "hygiene") {
		t.Fatalf("правила %v", got)
	}
	if !strings.Contains(strings.SplitN(string(out), "\n", 2)[0], ".golangci.platform.yml и .golangci.local.yml") {
		t.Fatalf("заголовок: %q", strings.SplitN(string(out), "\n", 2)[0])
	}
}

// Порядок слоёв: скаляр автора перекрывает скаляр платформы, а тот — эталон; списки дописываются по порядку.
func TestBuildLayerOrder(t *testing.T) {
	out, _, err := buildLayers(t,
		"run:\n  timeout: 7m\nlinters:\n  enable: [misspell]\n",
		"run:\n  timeout: 9m\nlinters:\n  enable: [godot]\n", "example.com/svc")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "timeout: 9m") || strings.Contains(s, "timeout: 7m") {
		t.Fatalf("скаляр автора не перекрыл платформу:\n%s", s)
	}
	if i, j := strings.Index(s, "- misspell"), strings.Index(s, "- godot"); i < 0 || j < 0 || i > j {
		t.Fatalf("списки: платформа, затем автор:\n%s", s)
	}
}

func TestBuildPlatformRulePrefix(t *testing.T) {
	_, _, err := buildLayers(t, strings.Replace(platformRule, "platform-x", "my-x", 1), "", "example.com/svc")
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), ".golangci.platform.yml") || !strings.Contains(err.Error(), "platform-") || !strings.Contains(err.Error(), "my-x") {
		t.Fatalf("err = %v", err)
	}
	// Правило эталона в файле платформы — тоже не platform-*: перекрывать эталон платформа не может.
	_, _, err = buildLayers(t, "linters:\n  settings:\n    depguard:\n      rules:\n        hygiene:\n          files: [x]\n", "", "example.com/svc")
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "hygiene") {
		t.Fatalf("err = %v", err)
	}
}

// Одно имя правила в файле платформы и в файле автора — понятная ошибка с именем и обоими файлами.
func TestBuildLayerConflict(t *testing.T) {
	_, _, err := buildLayers(t, platformRule, strings.Replace(localRule, "local-y", "platform-x", 1), "example.com/svc")
	if !errors.Is(err, ErrInput) {
		t.Fatalf("err = %v", err)
	}
	for _, s := range []string{"platform-x", ".golangci.platform.yml", ".golangci.local.yml"} {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("в ошибке нет %q: %v", s, err)
		}
	}
	// Префикс platform- в файле автора занят и без совпадения.
	_, _, err = buildLayers(t, "", strings.Replace(localRule, "local-y", "platform-z", 1), "example.com/svc")
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), "platform-z") {
		t.Fatalf("err = %v", err)
	}
}

// null в файле платформы отключает правило профиля так же, как в файле автора; модулю платформы — нельзя.
func TestBuildPlatformNull(t *testing.T) {
	null := "linters:\n  settings:\n    depguard:\n      rules:\n        golden-grpc: null\n"
	out, disabled, err := buildLayers(t, null, localRule, "example.com/svc")
	if err != nil || !slices.Equal(disabled, []string{"golden-grpc"}) {
		t.Fatalf("err=%v disabled=%v", err, disabled)
	}
	if got := rules(t, out); slices.Contains(got, "golden-grpc") {
		t.Fatalf("правила %v", got)
	}
	if _, _, err := buildLayers(t, null, "", "github.com/a1exv1/go-platform-core"); err == nil || !strings.Contains(err.Error(), ".golangci.platform.yml") {
		t.Fatalf("err = %v", err)
	}
	_, _, err = buildLayers(t, "run:\n  timeout: null\n", "", "example.com/svc")
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), ".golangci.platform.yml") {
		t.Fatalf("err = %v", err)
	}
}

func TestBadPlatformYAML(t *testing.T) {
	_, _, err := buildLayers(t, "linters: [\n", "", "example.com/svc")
	if !errors.Is(err, ErrInput) || !strings.Contains(err.Error(), ".golangci.platform.yml") {
		t.Fatalf("err = %v", err)
	}
}
