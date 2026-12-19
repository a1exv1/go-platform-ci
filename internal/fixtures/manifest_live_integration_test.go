//go:build integration

package fixtures

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/a1exv1/go-platform-ci/toolset"
)

// versionArgs — аргументы, которыми инструмент печатает версию и выходит с кодом 0.
var versionArgs = map[string][]string{
	"ko":           {"version"},
	"go-arch-lint": {"version"},
}

// TestManifestLive сверяет встроенный манифест и дополнение ci (.platform-tools.yaml) с живыми выпусками:
// файл сумм имеет закреплённый хеш, имя вложения для каждой из четырёх платформ стоит в нём ровно одной
// строкой, а бинарник для платформы теста устанавливается и запускается. Переименованные вложения
// у новой версии, которую поднял Renovate, роняют тест в PR.
func TestManifestLive(t *testing.T) {
	tools, err := toolset.Load(filepath.Join(repoRoot(t), ".platform-tools.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	platforms := [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}, {"darwin", "amd64"}}
	for _, tool := range tools {
		if tool.Repo == "" {
			continue // go run из исходников, выпуска нет
		}
		t.Run(tool.Name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			// Файлы сумм платформ могут отличаться по имени (ChecksumsName), скачиваем каждый один раз.
			sums := map[string][]byte{}
			for _, pl := range platforms {
				r, err := tool.Resolve(pl[0], pl[1])
				if err != nil {
					t.Fatalf("%s/%s: %v", pl[0], pl[1], err)
				}
				if r.FromSource {
					// Вложения нет только там, где манифест это явно говорит (platforms: none).
					if tool.Platforms[pl[0]+"/"+pl[1]].None {
						t.Logf("%s/%s: вложения нет по манифесту (none)", pl[0], pl[1])
						continue
					}
					t.Errorf("%s/%s: у записи с repo нет вложения (%s)", pl[0], pl[1], r.Reason)
					continue
				}
				body, ok := sums[r.ChecksumsName]
				if !ok {
					body = download(ctx, t, tool, r.ChecksumsName)
					sum := sha256.Sum256(body)
					if got := hex.EncodeToString(sum[:]); got != tool.ChecksumsSHA256 {
						t.Fatalf("файл сумм %s: sha256 %s, в манифесте %s", r.ChecksumsName, got, tool.ChecksumsSHA256)
					}
					sums[r.ChecksumsName] = body
				}
				if n := countLines(body, r.Asset); n != 1 {
					t.Errorf("%s/%s: вложение %s встречается в %s %d раз, ожидалась 1", pl[0], pl[1], r.Asset, r.ChecksumsName, n)
				}
			}

			inst := &toolset.Installer{Dir: t.TempDir(), Log: io.Discard}
			bin, err := inst.Install(ctx, tool)
			if errors.Is(err, toolset.ErrFromSource) {
				if !supported(runtime.GOOS, runtime.GOARCH) {
					t.Skipf("платформа теста %s/%s не из поддерживаемых", runtime.GOOS, runtime.GOARCH)
				}
				if tool.Platforms[runtime.GOOS+"/"+runtime.GOARCH].None {
					t.Skipf("для %s/%s вложения нет по манифесту (none)", runtime.GOOS, runtime.GOARCH)
				}
				t.Fatalf("у записи с repo нет бинарника для %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
			}
			if err != nil {
				t.Fatalf("установка для %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
			}
			args, ok := versionArgs[tool.Name]
			if !ok {
				args = []string{"--version"}
			}
			out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput() //nolint:gosec // бинарник проверен установщиком
			if err != nil {
				t.Fatalf("%s %s: %v\n%s", bin, strings.Join(args, " "), err, out)
			}
			// Версия манифеста без «v» входит в вывод (gotestsum печатает с «v», остальные без).
			if want := strings.TrimPrefix(tool.Version, "v"); !bytes.Contains(out, []byte(want)) {
				t.Errorf("вывод версии не содержит %s:\n%s", want, out)
			}
		})
	}
}

func supported(goos, goarch string) bool {
	for _, p := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "arm64"}, {"darwin", "amd64"}} {
		if p[0] == goos && p[1] == goarch {
			return true
		}
	}
	return false
}

func download(ctx context.Context, t *testing.T, tool toolset.Tool, file string) []byte {
	t.Helper()
	u := toolset.DefaultBaseURL + "/" + tool.Repo + "/releases/download/" + tool.Version + "/" + file
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // адрес собран из манифеста
	if err != nil {
		t.Fatalf("скачивание %s: %v", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("скачивание %s: HTTP %s", u, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		t.Fatalf("чтение %s: %v", u, err)
	}
	return body
}

// countLines считает строки файла сумм вида `<hex>␠␠<имя>` или `<hex>␠*<имя>` для name.
func countLines(sums []byte, name string) int {
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			n++
		}
	}
	return n
}
