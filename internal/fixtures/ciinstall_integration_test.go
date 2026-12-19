//go:build integration

package fixtures

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"go.yaml.in/yaml/v4"
)

// Ветка скачивания ci-install и ci-install-service (удалённый include) на локальном include:
// CI_INSTALL_REF заменяет ?ref=, CI_RELEASES_URL — адрес httptest вместо GitHub Releases.

const ciInstallTag = "v9.9.9"

// releaseAssetName — имя вложения выпуска для платформы раннера; на прочих платформах тест пропускается.
func releaseAssetName(t *testing.T) string {
	t.Helper()
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64":
		return "platform-ci_" + runtime.GOOS + "_" + runtime.GOARCH
	}
	t.Skipf("нет вложения выпуска для %s/%s", runtime.GOOS, runtime.GOARCH)
	return ""
}

var (
	releaseBinOnce sync.Once
	releaseBin     []byte
	releaseBinErr  error
)

// releaseBinary — platform-ci платформы раннера, собранный как в задаче dist: версия ciInstallTag через -ldflags.
func releaseBinary(t *testing.T) []byte {
	t.Helper()
	releaseBinOnce.Do(func() {
		out := filepath.Join(os.TempDir(), fmt.Sprintf("platform-ci-release-%d", os.Getpid()))
		defer func() { _ = os.Remove(out) }()
		cmd := exec.Command("go", "build", "-trimpath",
			"-ldflags", "-s -w -X github.com/a1exv1/go-platform-ci/internal/cli.version="+ciInstallTag,
			"-o", out, "./cmd/platform-ci")
		cmd.Dir = repoRoot(t)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			releaseBinErr = fmt.Errorf("go build: %w\n%s", err, b)
			return
		}
		releaseBin, releaseBinErr = os.ReadFile(out)
	})
	if releaseBinErr != nil {
		t.Fatal(releaseBinErr)
	}
	return releaseBin
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// releaseServer отдаёт files по путям /<тег>/<имя> и считает запросы.
type releaseServer struct {
	*httptest.Server
	requests atomic.Int64
}

func newReleaseServer(t *testing.T, files map[string][]byte) *releaseServer {
	t.Helper()
	s := &releaseServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(s.Close)
	return s
}

// ciInstallProject — каталог проекта с go.yml и service.yml рабочей копии (локальный include) и
// каталог с подложенным go: он пишет аргументы в файл go.log проекта; при FAKE_GO_INSTALL=1 кладёт
// в $GOBIN platform-ci, печатающий CI_INSTALL_REF, иначе падает.
func ciInstallProject(t *testing.T) (dir string, env []string) {
	t.Helper()
	root := repoRoot(t)
	dir = t.TempDir()
	writeFile(t, filepath.Join(dir, "Taskfile.yml"), fmt.Sprintf(`version: "3"

includes:
  go: { taskfile: %s, flatten: true }
  service: { taskfile: %s, flatten: true }
`, filepath.Join(root, "taskfiles", "go.yml"), filepath.Join(root, "taskfiles", "service.yml")))
	fake := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$*" >>"$FAKE_GO_LOG"
if [ "${FAKE_GO_INSTALL:-}" = 1 ]; then
  printf '#!/bin/sh\necho %s\n' "$FAKE_GO_VERSION" >"$GOBIN/platform-ci"
  chmod +x "$GOBIN/platform-ci"
  exit 0
fi
echo "go: подложенный go не должен вызываться" >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(fake, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env = []string{
		"PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH"),
		"FAKE_GO_LOG=" + filepath.Join(dir, "go.log"),
		// Окружение процесса перекрывает переменные Task: служебные переменные задаются только в тесте.
		"CI_INSTALL_REF=", "CI_RELEASES_URL=",
	}
	return dir, env
}

// assertGoNotCalled — подложенный go не вызывался.
func assertGoNotCalled(t *testing.T, dir string) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(dir, "go.log")); err == nil {
		t.Fatalf("вызван go: %s", b)
	}
}

// assertNotInstalled — в .bin нет platform-ci и временных каталогов установки.
func assertNotInstalled(t *testing.T, dir string) {
	t.Helper()
	if fileExists(filepath.Join(dir, ".bin", "platform-ci")) {
		t.Fatal(".bin/platform-ci появился")
	}
	assertNoTempDirs(t, dir)
}

func assertNoTempDirs(t *testing.T, dir string) {
	t.Helper()
	left, _ := filepath.Glob(filepath.Join(dir, ".bin", ".platform-ci-*"))
	if len(left) > 0 {
		t.Fatalf("остались временные каталоги: %v", left)
	}
}

func TestCIInstallDownload(t *testing.T) {
	t.Parallel()
	name := releaseAssetName(t)
	bin := releaseBinary(t)
	srv := newReleaseServer(t, map[string][]byte{
		ciInstallTag + "/checksums.txt": fmt.Appendf(nil, "%s  platform-ci_other_arch\n%s  %s\n",
			strings.Repeat("0", 64), sha256Hex(bin), name),
		ciInstallTag + "/" + name: bin,
	})
	for _, task := range []string{"ci-install", "ci-install-service"} {
		t.Run(task, func(t *testing.T) {
			dir, env := ciInstallProject(t)
			args := []string{"-d", dir, task, "CI_INSTALL_REF=" + ciInstallTag, "CI_RELEASES_URL=" + srv.URL}
			before := srv.requests.Load()
			out, err := run(t, dir, env, "task", args...)
			expect(t, true, out, err)
			assertGoNotCalled(t, dir)
			assertNoTempDirs(t, dir)
			if n := srv.requests.Load() - before; n != 2 {
				t.Errorf("запросов к выпуску %d, ожидалось 2 (checksums.txt и %s)", n, name)
			}
			got, err := run(t, dir, nil, filepath.Join(dir, ".bin", "platform-ci"), "version")
			if err != nil || strings.TrimSpace(got) != ciInstallTag {
				t.Fatalf(".bin/platform-ci version = %q (err=%v), ожидалось %s", got, err, ciInstallTag)
			}
			// Повтор: status (platform-ci version = ref) пропускает задачу, сети нет.
			before = srv.requests.Load()
			out, err = run(t, dir, env, "task", args...)
			expect(t, true, out, err)
			if n := srv.requests.Load() - before; n != 0 {
				t.Errorf("повтор сделал %d запросов к выпуску, ожидалось 0", n)
			}
		})
	}
}

func TestCIInstallBadHash(t *testing.T) {
	t.Parallel()
	name := releaseAssetName(t)
	bin := releaseBinary(t)
	want := strings.Repeat("ab", 32)
	srv := newReleaseServer(t, map[string][]byte{
		ciInstallTag + "/checksums.txt": fmt.Appendf(nil, "%s  %s\n", want, name),
		ciInstallTag + "/" + name:       bin,
	})
	dir, env := ciInstallProject(t)
	out, err := run(t, dir, env, "task", "-d", dir, "ci-install", "CI_INSTALL_REF="+ciInstallTag, "CI_RELEASES_URL="+srv.URL)
	expect(t, false, out, err)
	for _, s := range []string{"ожидался " + want, "получен " + sha256Hex(bin)} {
		if !strings.Contains(out, s) {
			t.Errorf("в выводе нет %q:\n%s", s, tail(out, 10))
		}
	}
	assertGoNotCalled(t, dir)
	assertNotInstalled(t, dir)
}

func TestCIInstall404(t *testing.T) {
	t.Parallel()
	name := releaseAssetName(t)
	cases := map[string]map[string][]byte{
		// Бинарника под платформу в выпуске нет.
		"binary": {ciInstallTag + "/checksums.txt": fmt.Appendf(nil, "%s  %s\n", strings.Repeat("0", 64), name)},
		// Выпуска нет вовсе.
		"release": {},
	}
	for c, files := range cases {
		t.Run(c, func(t *testing.T) {
			srv := newReleaseServer(t, files)
			dir, env := ciInstallProject(t)
			out, err := run(t, dir, env, "task", "-d", dir, "ci-install", "CI_INSTALL_REF="+ciInstallTag, "CI_RELEASES_URL="+srv.URL)
			expect(t, false, out, err)
			if !strings.Contains(out, "ci-install: не удалось скачать "+srv.URL+"/"+ciInstallTag+"/") {
				t.Errorf("в выводе нет адреса нескачанного файла:\n%s", tail(out, 10))
			}
			assertGoNotCalled(t, dir)
			assertNotInstalled(t, dir)
		})
	}
}

// Ссылка не тег (ветка, SHA, неполная версия) — go install и строка лога, к выпуску не обращаемся.
func TestCIInstallNonTag(t *testing.T) {
	t.Parallel()
	srv := newReleaseServer(t, nil)
	for _, ref := range []string{"main", "1427f7d", "v1.2", "v1.2.3-rc.1"} {
		t.Run(ref, func(t *testing.T) {
			dir, env := ciInstallProject(t)
			env = append(env, "FAKE_GO_INSTALL=1", "FAKE_GO_VERSION="+ref)
			out, err := run(t, dir, env, "task", "-d", dir, "ci-install", "CI_INSTALL_REF="+ref, "CI_RELEASES_URL="+srv.URL)
			expect(t, true, out, err)
			line := "ci-install: platform-ci@" + ref + " — go install (ссылка не тег выпуска)"
			if !strings.Contains(out, line) {
				t.Errorf("в выводе нет строки %q:\n%s", line, tail(out, 10))
			}
			if got, want := readFile(t, filepath.Join(dir, "go.log")), "install github.com/a1exv1/go-platform-ci/cmd/platform-ci@"+ref+"\n"; got != want {
				t.Errorf("аргументы go = %q, ожидалось %q", got, want)
			}
			if got := readFile(t, filepath.Join(dir, ".bin", "platform-ci")); !strings.Contains(got, "echo "+ref) {
				t.Errorf(".bin/platform-ci не от go install: %q", got)
			}
			assertNoTempDirs(t, dir)
		})
	}
	if n := srv.requests.Load(); n != 0 {
		t.Errorf("запросов к выпуску %d, ожидалось 0", n)
	}
}

// Платформа — из uname (подложенного в PATH): имена вложений четырёх платформ, для прочих — go install
// и строка лога. Содержимое вложения не запускается, поэтому годятся любые байты с верным хешем.
func TestCIInstallPlatform(t *testing.T) {
	t.Parallel()
	asset := []byte("binary")
	files := map[string][]byte{}
	var sums strings.Builder
	for _, p := range []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"} {
		files[ciInstallTag+"/platform-ci_"+p] = asset
		fmt.Fprintf(&sums, "%s  platform-ci_%s\n", sha256Hex(asset), p)
	}
	files[ciInstallTag+"/checksums.txt"] = []byte(sums.String())
	srv := newReleaseServer(t, files)
	cases := []struct{ s, m, want string }{
		{"Linux", "x86_64", "platform-ci_linux_amd64"},
		{"Linux", "aarch64", "platform-ci_linux_arm64"},
		{"Darwin", "x86_64", "platform-ci_darwin_amd64"},
		{"Darwin", "arm64", "platform-ci_darwin_arm64"},
		{"FreeBSD", "amd64", ""},
		{"Linux", "riscv64", ""},
	}
	for _, c := range cases {
		t.Run(c.s+"/"+c.m, func(t *testing.T) {
			dir, env := ciInstallProject(t)
			fake := t.TempDir()
			uname := "#!/bin/sh\ncase $1 in -s) echo " + c.s + " ;; -m) echo " + c.m + " ;; *) exit 1 ;; esac\n"
			if err := os.WriteFile(filepath.Join(fake, "uname"), []byte(uname), 0o755); err != nil {
				t.Fatal(err)
			}
			for i, e := range env {
				if v, ok := strings.CutPrefix(e, "PATH="); ok {
					env[i] = "PATH=" + fake + string(os.PathListSeparator) + v
				}
			}
			env = append(env, "FAKE_GO_INSTALL=1", "FAKE_GO_VERSION="+ciInstallTag)
			out, err := run(t, dir, env, "task", "-d", dir, "ci-install", "CI_INSTALL_REF="+ciInstallTag, "CI_RELEASES_URL="+srv.URL)
			expect(t, true, out, err)
			got := readFile(t, filepath.Join(dir, ".bin", "platform-ci"))
			if c.want != "" {
				assertGoNotCalled(t, dir)
				if got != string(asset) {
					t.Errorf(".bin/platform-ci = %q, ожидалось вложение %s", got, c.want)
				}
				return
			}
			line := fmt.Sprintf("ci-install: platform-ci@%s — go install (нет бинарника для %s/%s)",
				ciInstallTag, strings.ToLower(c.s), c.m)
			if !strings.Contains(out, line) {
				t.Errorf("в выводе нет строки %q:\n%s", line, tail(out, 10))
			}
			if !strings.Contains(got, "echo "+ciInstallTag) {
				t.Errorf(".bin/platform-ci не от go install: %q", got)
			}
		})
	}
}

// ci-install (go.yml) и ci-install-service (service.yml) — один текст с точностью до имени задачи,
// и адрес выпусков по умолчанию у них один.
func TestCIInstallSameInBothTaskfiles(t *testing.T) {
	t.Parallel()
	type taskfile struct {
		Vars  map[string]any `yaml:"vars"`
		Tasks map[string]any `yaml:"tasks"`
	}
	load := func(f, name string) (task, url any) {
		var tf taskfile
		if err := yaml.Unmarshal([]byte(readFile(t, filepath.Join(repoRoot(t), "taskfiles", f))), &tf); err != nil {
			t.Fatal(err)
		}
		m, ok := tf.Tasks[name].(map[string]any)
		if !ok {
			t.Fatalf("%s: нет задачи %s", f, name)
		}
		delete(m, "desc")
		b, err := yaml.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), name+":", "ci-install:"), tf.Vars["CI_RELEASES_URL"]
	}
	goTask, goURL := load("go.yml", "ci-install")
	svcTask, svcURL := load("service.yml", "ci-install-service")
	if goTask != svcTask {
		t.Errorf("тела задач различаются:\n--- go.yml ci-install\n%s\n--- service.yml ci-install-service\n%s", goTask, svcTask)
	}
	if goURL == nil || !reflect.DeepEqual(goURL, svcURL) {
		t.Errorf("CI_RELEASES_URL: go.yml %v, service.yml %v", goURL, svcURL)
	}
}
