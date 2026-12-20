package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/a1exv1/go-platform-ci/toolset"
)

// fakeTools — выпуски всех инструментов встроенного манифеста с бинарниками на httptest.
// Дополнение .platform-tools.yaml в текущем каталоге перенаправляет их на сервер
// (repo test/<имя>, те же версии); govulncheck остаётся только из исходников.
type fakeTools struct {
	mu    sync.Mutex
	files map[string][]byte
	hits  int
}

func (f *fakeTools) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits
}

// newFakeTools поднимает сервер и пишет дополнение; если breakSum, у ko
// в дополнении неверный checksums_sha256.
func newFakeTools(t *testing.T, breakSum bool) *fakeTools {
	t.Helper()
	f := &fakeTools{files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits++
		body, ok := f.files[r.URL.Path]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	old := toolBaseURL
	toolBaseURL = srv.URL
	t.Cleanup(func() { toolBaseURL = old })

	tools, err := toolset.Load("")
	if err != nil {
		t.Fatal(err)
	}
	var overlay strings.Builder
	overlay.WriteString("tools:\n")
	for _, tl := range tools {
		if tl.Repo == "" {
			continue
		}
		asset := fmt.Sprintf("%s_%s_%s", tl.Name, runtime.GOOS, runtime.GOARCH)
		body := []byte("#!/bin/sh\necho " + tl.Name + "\n")
		bs := sha256.Sum256(body)
		sums := hex.EncodeToString(bs[:]) + "  " + asset + "\n"
		ss := sha256.Sum256([]byte(sums))
		sumsHash := hex.EncodeToString(ss[:])
		if breakSum && tl.Name == "ko" {
			sumsHash = strings.Repeat("0", 64)
		}
		base := "/test/" + tl.Name + "/releases/download/" + tl.Version + "/"
		f.files[base+asset] = body
		f.files[base+"sums.txt"] = []byte(sums)
		fmt.Fprintf(&overlay, "  - name: %s\n    repo: test/%s\n    version: %s\n    checksums_sha256: %s\n"+
			"    checksums: sums.txt\n    asset: %s_{{.OS}}_{{.Arch}}\n    go_package: %s\n",
			tl.Name, tl.Name, tl.Version, sumsHash, tl.Name, tl.GoPackage)
	}
	if err := os.WriteFile(".platform-tools.yaml", []byte(overlay.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

type execCall struct {
	argv0 string
	argv  []string
}

func stubExec(t *testing.T) *[]execCall {
	t.Helper()
	var calls []execCall
	old := execTool
	execTool = func(argv0 string, argv, _ []string) error {
		calls = append(calls, execCall{argv0, argv})
		return nil
	}
	t.Cleanup(func() { execTool = old })
	return &calls
}

// toolPath — абсолютный путь бинарника в каталоге по умолчанию .bin/tools.
func toolPath(t *testing.T, name, version string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(".bin", "tools", name, version, name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestToolRunExecs(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	calls := stubExec(t)
	code, _, stderr := run(t, nil, "tool", "run", "gotestsum", "--", "--format", "pkgname", "./...")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	bin := toolPath(t, "gotestsum", "v1.13.0")
	if len(*calls) != 1 {
		t.Fatalf("вызовы %v", *calls)
	}
	c := (*calls)[0]
	if c.argv0 != bin || !slices.Equal(c.argv, []string{bin, "--format", "pkgname", "./..."}) {
		t.Fatalf("exec %q %q", c.argv0, c.argv)
	}
	if !strings.Contains(stderr, "gotestsum v1.13.0 — скачан и проверен") {
		t.Fatalf("stderr %q", stderr)
	}
	// Без аргументов после имени и без -- тоже можно.
	if code, _, stderr := run(t, nil, "tool", "run", "gotestsum"); code != 0 || !slices.Equal((*calls)[1].argv, []string{bin}) {
		t.Fatalf("код %d %q %v", code, stderr, *calls)
	}
	// Аргументы без -- — ошибка: иначе флаги после имени неотличимы от флагов tool run.
	if code, _, stderr := run(t, nil, "tool", "run", "gotestsum", "./..."); code != 2 || !strings.Contains(stderr, "--") {
		t.Fatalf("без --: код %d %q", code, stderr)
	}
}

func TestToolRunFromSource(t *testing.T) {
	chdir(t, t.TempDir())
	calls := stubExec(t)
	code, _, stderr := run(t, nil, "tool", "run", "govulncheck", "--", "./...")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	c := (*calls)[0]
	if c.argv0 != goBin || !slices.Equal(c.argv, []string{"go", "run", "golang.org/x/vuln/cmd/govulncheck@v1.11.0", "./..."}) {
		t.Fatalf("exec %q %q", c.argv0, c.argv)
	}
	want := "platform-ci tool: собираю govulncheck v1.11.0 из исходников, это займёт минуты\n" +
		"platform-ci tool: govulncheck v1.11.0 — go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 (у инструмента нет выпусков с бинарниками)\n"
	if stderr != want {
		t.Fatalf("stderr %q\nwant %q", stderr, want)
	}
}

func TestToolRunVersionOverride(t *testing.T) {
	chdir(t, t.TempDir())
	f := newFakeTools(t, false)
	calls := stubExec(t)
	code, _, stderr := run(t, nil, "tool", "run", "--version", "v1.12.0", "gotestsum", "--", "-h")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	if c := (*calls)[0]; !slices.Equal(c.argv, []string{"go", "run", "gotest.tools/gotestsum@v1.12.0", "-h"}) {
		t.Fatalf("exec %q", c.argv)
	}
	if !strings.Contains(stderr, "(версия перекрыта флагом --version)") || f.requests() != 0 {
		t.Fatalf("stderr %q, запросов %d", stderr, f.requests())
	}
}

func TestToolUnknown(t *testing.T) {
	chdir(t, t.TempDir())
	calls := stubExec(t)
	for _, args := range [][]string{
		{"tool", "run", "nope"},
		{"tool", "path", "nope"},
		{"tool", "install", "gotestsum", "nope"},
		{"tool", "run"},
		{"tool", "path"},
		{"tool", "path", "a", "b"},
		{"tool", "list", "x"},
		{"tool"},
		{"tool", "fly"},
	} {
		if code, _, stderr := run(t, nil, args...); code != 2 || stderr == "" {
			t.Errorf("%q: код %d %q", args, code, stderr)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("exec при ошибке аргументов: %v", *calls)
	}
}

func TestToolBadOverlay(t *testing.T) {
	chdir(t, t.TempDir())
	if err := os.WriteFile(".platform-tools.yaml", []byte("tools:\n  - name: X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"tool", "run", "gotestsum"}, {"tool", "list"}, {"tool", "install"}} {
		if code, _, stderr := run(t, nil, args...); code != 2 || !strings.Contains(stderr, ".platform-tools.yaml") {
			t.Errorf("%q: код %d %q", args, code, stderr)
		}
	}
	// --overlay указывает на другой файл.
	if err := os.WriteFile("other.yaml", []byte("tools: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(t, nil, "tool", "list", "--overlay", "other.yaml"); code != 2 || !strings.Contains(stderr, "other.yaml") {
		t.Fatalf("код %d %q", code, stderr)
	}
}

func TestToolVerifyFail(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, true)
	calls := stubExec(t)
	code, _, stderr := run(t, nil, "tool", "run", "ko", "--", "version")
	if code != 1 || !strings.Contains(stderr, "файл сумм ko v0.19.2: ожидался") {
		t.Fatalf("код %d %q", code, stderr)
	}
	if len(*calls) != 0 {
		t.Fatalf("exec после ошибки проверки: %v", *calls)
	}
	if code, _, _ := run(t, nil, "tool", "path", "ko"); code != 1 {
		t.Fatalf("path: код %d", code)
	}
}

func TestToolPathFromSource(t *testing.T) {
	chdir(t, t.TempDir())
	code, stdout, stderr := run(t, nil, "tool", "path", "govulncheck")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "platform-ci tool run govulncheck") {
		t.Fatalf("код %d %q %q", code, stdout, stderr)
	}
}

func TestToolPath(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	code, stdout, stderr := run(t, nil, "tool", "path", "buf")
	if code != 0 || stdout != toolPath(t, "buf", "v1.76.0")+"\n" {
		t.Fatalf("код %d %q %q", code, stdout, stderr)
	}
}

func TestToolInstallAll(t *testing.T) {
	chdir(t, t.TempDir())
	f := newFakeTools(t, false)
	dir := filepath.Join(t.TempDir(), "tools")
	env := map[string]string{"PLATFORM_CI_TOOLS_DIR": dir}
	code, stdout, stderr := run(t, env, "tool", "install")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	tools, _ := toolset.Load(".platform-tools.yaml")
	for _, tl := range tools {
		bin := filepath.Join(dir, tl.Name, tl.Version, tl.Name)
		_, err := os.Stat(bin)
		if tl.Repo == "" {
			if err == nil {
				t.Errorf("%s: бинарник у инструмента только из исходников", tl.Name)
			}
			if !strings.Contains(stderr, tl.Name+" "+tl.Version+": ставить нечего") {
				t.Errorf("%s: нет строки о причине: %q", tl.Name, stderr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tl.Name, err)
		}
	}
	if stdout != "" {
		t.Fatalf("stdout %q", stdout)
	}
	// Повторно — без сети и без строк о скачивании.
	before := f.requests()
	code, _, stderr = run(t, env, "tool", "install", "ko", "buf")
	if code != 0 || f.requests() != before || strings.Contains(stderr, "скачан") {
		t.Fatalf("код %d, запросов %d, %q", code, f.requests()-before, stderr)
	}
	// --dir перекрывает PLATFORM_CI_TOOLS_DIR.
	other := t.TempDir()
	if code, _, stderr := run(t, env, "tool", "install", "--dir", other, "ko"); code != 0 {
		t.Fatalf("код %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(other, "ko", "v0.19.2", "ko")); err != nil {
		t.Fatal(err)
	}
	// --version: ставить нечего, go run при запуске.
	if code, _, stderr := run(t, env, "tool", "install", "--version", "v0.18.0", "ko"); code != 0 || !strings.Contains(stderr, "версия перекрыта флагом --version") {
		t.Fatalf("код %d %q", code, stderr)
	}
	if code, _, _ := run(t, env, "tool", "install", "--version", "v0.18.0"); code != 2 {
		t.Fatalf("--version без имён: код %d", code)
	}
}

func TestToolList(t *testing.T) {
	chdir(t, t.TempDir())
	newFakeTools(t, false)
	if code, _, stderr := run(t, nil, "tool", "install", "gotestsum"); code != 0 {
		t.Fatalf("код %d %q", code, stderr)
	}
	// .lock рядом с каталогами версий не мешает.
	if _, err := os.Stat(filepath.Join(".bin", "tools", "gotestsum", ".lock")); err != nil {
		t.Fatalf("нет .lock: %v", err)
	}
	code, stdout, stderr := run(t, nil, "tool", "list")
	if code != 0 {
		t.Fatalf("код %d %q", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	tools, _ := toolset.Load(".platform-tools.yaml")
	if len(lines) != len(tools)+1 {
		t.Fatalf("строк %d, записей %d:\n%s", len(lines), len(tools), stdout)
	}
	want := map[string][]string{
		"gotestsum":   {"gotestsum", "v1.13.0", "дополнение", "binary", "установлен"},
		"ko":          {"ko", "v0.19.2", "дополнение", "binary", "нет"},
		"govulncheck": {"govulncheck", "v1.11.0", "встроенный", "go", "run", "нет"},
	}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if w, ok := want[f[0]]; ok {
			if !slices.Equal(f, w) {
				t.Errorf("строка %q, ожидалось %q", f, w)
			}
			delete(want, f[0])
		}
	}
	if len(want) != 0 {
		t.Fatalf("нет строк для %v:\n%s", want, stdout)
	}
}

// Ошибка имён вложений для платформы — ошибка манифеста: код 2, без сети.
func TestToolUnsupportedPlatform(t *testing.T) {
	chdir(t, t.TempDir())
	f := newFakeTools(t, false)
	calls := stubExec(t)
	oldOS, oldArch := toolGOOS, toolGOARCH
	toolGOOS, toolGOARCH = "windows", "amd64"
	t.Cleanup(func() { toolGOOS, toolGOARCH = oldOS, oldArch })
	for _, args := range [][]string{
		{"tool", "run", "gotestsum"},
		{"tool", "path", "gotestsum"},
		{"tool", "install", "gotestsum"},
		{"tool", "install"},
	} {
		if code, _, stderr := run(t, nil, args...); code != 2 || !strings.Contains(stderr, "windows/amd64") {
			t.Errorf("%q: код %d %q", args, code, stderr)
		}
	}
	if len(*calls) != 0 || f.requests() != 0 {
		t.Fatalf("exec %v, запросов %d", *calls, f.requests())
	}
	// image получает ko тем же путём.
	stubTool(t, "", nil)
	if err := os.MkdirAll(filepath.Join("cmd", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(t, ghMain, "image", "--push"); code != 2 || !strings.Contains(stderr, "windows/amd64") {
		t.Fatalf("image: код %d %q", code, stderr)
	}
}

// Флаги задаются до имён во всех действиях; флаг после имени — код 2, а не имя.
func TestToolFlagsAfterNames(t *testing.T) {
	chdir(t, t.TempDir())
	f := newFakeTools(t, false)
	calls := stubExec(t)
	for _, args := range [][]string{
		{"tool", "path", "ko", "--dir", "x"},
		{"tool", "install", "ko", "--dir", "x"},
		{"tool", "list", "--dir"},
		{"tool", "list", "ko"},
	} {
		if code, _, stderr := run(t, nil, args...); code != 2 || stderr == "" {
			t.Errorf("%q: код %d %q", args, code, stderr)
		}
	}
	if code, _, stderr := run(t, nil, "tool", "path", "ko", "--dir", "x"); !strings.Contains(stderr, "флаги задаются до имён") {
		t.Errorf("код %d %q", code, stderr)
	}
	if len(*calls) != 0 || f.requests() != 0 {
		t.Fatalf("exec %v, запросов %d", *calls, f.requests())
	}
}

func TestToolInstallDedupe(t *testing.T) {
	chdir(t, t.TempDir())
	code, _, stderr := run(t, nil, "tool", "install", "--version", "v0.18.0", "ko", "ko")
	if code != 0 || strings.Count(stderr, "\n") != 1 {
		t.Fatalf("код %d %q", code, stderr)
	}
	code, _, stderr = run(t, nil, "tool", "install", "govulncheck", "govulncheck")
	if code != 0 || strings.Count(stderr, "ставить нечего") != 1 {
		t.Fatalf("код %d %q", code, stderr)
	}
}

// shims: обёртка на каждый инструмент манифеста (с дополнением) — запуск через tool run с абсолютными
// путями манифеста и каталога, без скачивания; устаревшая обёртка удаляется, чужой файл — нет.
func TestToolShims(t *testing.T) {
	// Абсолютные пути строятся от рабочего каталога: на macOS TempDir — ссылка /var → /private/var.
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	chdir(t, work)
	f := newFakeTools(t, false)
	out := filepath.Join(work, ".bin", "tool-shims")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := "#!/bin/sh\n" + shimMarker + "\nexec true\n"
	if err := os.WriteFile(filepath.Join(out, "removed-tool"), []byte(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "mine"), []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run(t, nil, "tool", "shims", "--out", ".bin/tool-shims")
	if code != 0 {
		t.Fatalf("код %d: %s", code, stderr)
	}
	if f.requests() != 0 {
		t.Fatalf("shims скачивает: %d запросов", f.requests())
	}
	if strings.TrimSpace(stdout) != out {
		t.Fatalf("stdout %q, ожидался абсолютный каталог %s", stdout, out)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(work, ".platform-tools.yaml")
	platformOverlay := filepath.Join(work, ".platform-tools.platform.yaml")
	dir := filepath.Join(work, ".bin", "tools")
	tools, _ := toolset.Load(".platform-tools.yaml")
	for _, tl := range tools {
		p := filepath.Join(out, tl.Name)
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("%s: %v", tl.Name, err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("%s: обёртка не исполняемая", tl.Name)
		}
		b, _ := os.ReadFile(p)
		want := "exec '" + self + "' tool run --platform-overlay '" + platformOverlay + "' --overlay '" + overlay + "' --dir '" + dir + "' '" + tl.Name + "' -- \"$@\"\n"
		if !strings.HasPrefix(string(b), "#!/bin/sh\n"+shimMarker+"\n") || !strings.HasSuffix(string(b), want) {
			t.Errorf("%s: содержимое\n%s\nожидался хвост\n%s", tl.Name, b, want)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "removed-tool")); !os.IsNotExist(err) {
		t.Errorf("устаревшая обёртка не удалена: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "mine")); err != nil {
		t.Errorf("чужой файл удалён: %v", err)
	}
	// Без --out — ошибка аргументов.
	if code, _, _ := run(t, nil, "tool", "shims"); code != 2 {
		t.Fatalf("без --out: код %d", code)
	}
	// Апостроф в пути не экранируется в sh — отказ, а не сломанная обёртка.
	if code, _, stderr := run(t, nil, "tool", "shims", "--out", filepath.Join(t.TempDir(), "it's")); code != 2 || !strings.Contains(stderr, "'") {
		t.Fatalf("апостроф: код %d %q", code, stderr)
	}
}

// Файл платформы .platform-tools.platform.yaml читается перед .platform-tools.yaml: list показывает
// источник, запись автора с тем же именем перекрывает; shims передают оба файла; --platform-overlay
// меняет путь.
func TestToolPlatformOverlay(t *testing.T) {
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	chdir(t, work)
	newFakeTools(t, false)
	if err := os.WriteFile(".platform-tools.platform.yaml", []byte(
		"tools:\n  - name: from-platform\n    version: v1.0.0\n    go_package: example.com/p\n  - name: ko\n    version: v0.0.1\n    go_package: example.com/ko\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := run(t, nil, "tool", "list")
	if code != 0 {
		t.Fatalf("код %d %q", code, stderr)
	}
	got := map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
		f := strings.Fields(l)
		got[f[0]] = f
	}
	if f := got["from-platform"]; len(f) < 3 || f[1] != "v1.0.0" || f[2] != "платформа" {
		t.Errorf("from-platform: %q", f)
	}
	// ko есть и у платформы, и у автора (.platform-tools.yaml newFakeTools): побеждает автор.
	if f := got["ko"]; len(f) < 3 || f[1] != "v0.19.2" || f[2] != "дополнение" {
		t.Errorf("ko: %q", f)
	}
	if code, _, stderr := run(t, nil, "tool", "shims", "--out", ".bin/tool-shims"); code != 0 {
		t.Fatalf("shims: код %d %q", code, stderr)
	}
	b, err := os.ReadFile(filepath.Join(work, ".bin", "tool-shims", "from-platform"))
	if err != nil || !strings.Contains(string(b), "--platform-overlay '"+filepath.Join(work, ".platform-tools.platform.yaml")+"'") {
		t.Fatalf("обёртка: %v\n%s", err, b)
	}
	// Другой путь файла платформы: запись from-platform пропадает.
	code, stdout, _ = run(t, nil, "tool", "list", "--platform-overlay", "missing.yaml")
	if code != 0 || strings.Contains(stdout, "from-platform") {
		t.Fatalf("код %d\n%s", code, stdout)
	}
	// Ошибка в файле платформы — код 2 с его именем.
	if err := os.WriteFile(".platform-tools.platform.yaml", []byte("tools: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run(t, nil, "tool", "list"); code != 2 || !strings.Contains(stderr, ".platform-tools.platform.yaml") {
		t.Fatalf("код %d %q", code, stderr)
	}
}
