//go:build release

package fixtures

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/distcheck"
)

var (
	releaseVersion = flag.String("version", "", "тег выпуска vX.Y.Z, вложения которого проверяются (пусто — тест пропускается)")
	releasesURL    = flag.String("releases-url", "https://github.com/a1exv1/go-platform-ci/releases/download",
		"адрес каталога выпусков: <адрес>/<тег>/<файл>")
)

// errNoAsset — у выпуска нет вложения с таким именем (404).
var errNoAsset = errors.New("нет вложения")

// TestReleaseAssets проверяет опубликованный выпуск platform-ci (задача release-assets в ci.yml на теге):
//   - четыре бинарника и checksums.txt скачиваются без токена, суммы сходятся, формат и архитектура
//     верные, бинарник платформы теста печатает тег (те же проверки, что dist-check до публикации);
//   - воспроизводимость: dist, собранный заново из исходника тега (git archive) задачей dist того же
//     тега, побайтно совпадает с вложениями. dist сам требует Go ровно DIST_GO_VERSION.
func TestReleaseAssets(t *testing.T) {
	version := *releaseVersion
	if version == "" {
		t.Skip("нет -version: тест проверяет опубликованный выпуск (task release-assets VERSION=vX.Y.Z)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// Вложения выпуска — в отдельный пустой каталог: distcheck требует ровно пять файлов.
	got := t.TempDir()
	names := []string{distcheck.ChecksumsFile}
	for _, p := range distcheck.Platforms {
		names = append(names, distcheck.BinaryName(p.OS, p.Arch))
	}
	for _, name := range names {
		url := *releasesURL + "/" + version + "/" + name
		mode := os.FileMode(0o755) // бинарник: distcheck проверяет бит исполнения и запускает его
		if name == distcheck.ChecksumsFile {
			mode = 0o644
		}
		if err := downloadAsset(ctx, url, filepath.Join(got, name), mode); err != nil {
			if errors.Is(err, errNoAsset) {
				t.Fatalf("выпуск %s: нет вложения %s (%s) — выпуск опубликован без бинарников platform-ci "+
					"или тег не выпущен", version, name, url)
			}
			t.Fatalf("выпуск %s: %v", version, err)
		}
	}
	if err := distcheck.Check(got, version, runtime.GOOS, runtime.GOARCH, runVersion); err != nil {
		t.Fatalf("вложения выпуска %s: %v", version, err)
	}

	// Исходник тега — без .git (сборка с -buildvcs=false от VCS не зависит). Taskfile тот же, что
	// собирал вложения при выпуске.
	root := repoRoot(t)
	src := t.TempDir()
	archive := filepath.Join(t.TempDir(), "src.tar")
	if out, err := run(t, root, nil, "git", "archive", "--format=tar", "-o", archive, version+"^{commit}"); err != nil {
		t.Fatalf("git archive %s: %v\n%s\n(тега нет в копии? git fetch origin tag %s)", version, err, out, version)
	}
	if out, err := run(t, src, nil, "tar", "-xf", archive); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	if out, err := task(t, src, "dist", "VERSION="+version); err != nil {
		t.Fatalf("task dist VERSION=%s из исходника тега: %v\n%s", version, err, tail(out, 30))
	}
	for _, name := range names[1:] {
		want, err := fileSHA256(filepath.Join(got, name))
		if err != nil {
			t.Fatal(err)
		}
		built, err := fileSHA256(filepath.Join(src, "dist", name))
		if err != nil {
			t.Fatal(err)
		}
		if built != want {
			t.Errorf("%s: сборка из исходника тега не воспроизводит вложение: собрано %s, в выпуске %s", name, built, want)
		}
	}
}

// downloadAsset скачивает url в path с правами mode; 404 — errNoAsset. Токен не передаётся: выпуск публичный.
func downloadAsset(ctx context.Context, url, path string, mode os.FileMode) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errNoAsset
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %s", url, resp.Status)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return fmt.Errorf("%s: %w", url, err)
	}
	return f.Close()
}

func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// runVersion запускает «<бинарник> version» и возвращает stdout (как dist-check).
func runVersion(path string) (string, error) {
	out, err := exec.Command(path, "version").Output()
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		return "", fmt.Errorf("%w: %s", err, ee.Stderr)
	}
	return string(out), err
}
