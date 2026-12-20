package toolset

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/a1exv1/go-platform-ci/internal/progress"
)

// DefaultBaseURL — адрес, с которого скачиваются вложения выпусков.
const DefaultBaseURL = "https://github.com"

// fileTimeout — таймаут скачивания одного файла клиентом по умолчанию.
const fileTimeout = 5 * time.Minute

// maxAttempts — попыток на файл при сетевой ошибке или HTTP 5xx.
const maxAttempts = 3

var (
	// maxFileSize — предел размера вложения и извлечённого бинарника.
	maxFileSize int64 = 512 << 20
	// maxChecksumsSize — предел размера файла сумм: он читается в память.
	maxChecksumsSize int64 = 1 << 20
	// retryDelay — пауза перед второй попыткой; перед третьей — вдвое больше.
	retryDelay = 2 * time.Second
	// staleTmpAge — возраст, после которого .tmp-* в каталоге инструментов
	// считается мусором упавшей установки.
	staleTmpAge = time.Hour
)

// verifiedFile — файл в каталоге версии с хешами, по которым бинарник проверен.
const verifiedFile = ".verified"

// ErrFromSource — у инструмента нет бинарника для платформы, он запускается через go run.
var ErrFromSource = errors.New("бинарника нет, инструмент запускается из исходников (go run)")

// VerifyError — хеш скачанного файла не совпал с ожидаемым.
type VerifyError struct {
	What, Want, Got string
}

func (e *VerifyError) Error() string {
	return fmt.Sprintf("%s: ожидался %s, получен %s", e.What, e.Want, e.Got)
}

// Installer скачивает, проверяет и раскладывает бинарники инструментов
// в <Dir>/<имя>/<версия>/.
type Installer struct {
	// Dir — каталог инструментов (обязателен).
	Dir string
	// BaseURL — по умолчанию DefaultBaseURL.
	BaseURL string
	// Client — по умолчанию клиент с таймаутом 5 минут на файл.
	Client *http.Client
	// GOOS, GOARCH — платформа; по умолчанию платформа самого процесса.
	GOOS, GOARCH string
	// Log — строки о скачивании и go run; по умолчанию os.Stderr.
	Log io.Writer
	// TTY — Log — терминал: скачивание показывается полосой прогресса в одну строку,
	// иначе строкой начала и строкой итога (см. progress.IsTerminal).
	TTY bool
}

// Command возвращает команду запуска инструмента: []string{путь} для бинарника
// или []string{"go", "run", pkg@версия}, если бинарника нет или версия перекрыта.
// При go run в Log пишется одна строка с причиной.
func (i *Installer) Command(ctx context.Context, t Tool, versionOverride string) ([]string, error) {
	version, reason := t.Version, ""
	if versionOverride != "" {
		version, reason = versionOverride, "версия перекрыта флагом --version"
	} else {
		goos, goarch := i.platform()
		r, err := t.Resolve(goos, goarch)
		if err != nil {
			return nil, err
		}
		if r.FromSource {
			reason = r.Reason
		}
	}
	if reason == "" {
		p, err := i.Install(ctx, t)
		if err != nil {
			return nil, err
		}
		return []string{p}, nil
	}
	ref := t.GoPackage + "@" + version
	progress.Source(i.log(), t.Name, version)
	_, _ = fmt.Fprintf(i.log(), "platform-ci tool: %s %s — go run %s (%s)\n", t.Name, version, ref, reason)
	return []string{"go", "run", ref}, nil
}

// Install ставит бинарник инструмента и возвращает путь к нему. Если бинарник
// уже на месте и .verified совпадает с манифестом, сеть не используется.
// Для инструмента без бинарника под платформу возвращает ErrFromSource.
func (i *Installer) Install(ctx context.Context, t Tool) (string, error) {
	if err := t.checkPathParts(); err != nil {
		return "", err
	}
	goos, goarch := i.platform()
	r, err := t.Resolve(goos, goarch)
	if err != nil {
		return "", err
	}
	if r.FromSource {
		return "", fmt.Errorf("%s %s: %w (%s)", t.Name, t.Version, ErrFromSource, r.Reason)
	}
	if i.Dir == "" {
		return "", errors.New("не задан каталог инструментов")
	}
	i.removeStaleTmp()
	target := filepath.Join(i.Dir, t.Name, t.Version)
	bin := filepath.Join(target, t.Name)
	if verified(target, t, r) {
		return bin, nil
	}

	// 1. Файл сумм: sha256 сверяется с манифестом.
	var sums bytes.Buffer
	gotSums, err := i.fetch(ctx, t, r.ChecksumsName, maxChecksumsSize, func() (io.Writer, error) {
		sums.Reset()
		return &sums, nil
	}, nil)
	if err != nil {
		return "", err
	}
	if gotSums != t.ChecksumsSHA256 {
		return "", &VerifyError{What: fmt.Sprintf("файл сумм %s %s", t.Name, t.Version), Want: t.ChecksumsSHA256, Got: gotSums}
	}
	wantAsset, err := assetSum(sums.Bytes(), r.Asset)
	if err != nil {
		return "", fmt.Errorf("файл сумм %s %s (%s): %w", t.Name, t.Version, r.ChecksumsName, err)
	}

	// 2. Вложение — во временный каталог рядом с целью.
	if err := os.MkdirAll(i.Dir, 0o750); err != nil {
		return "", fmt.Errorf("каталог инструментов: %w", err)
	}
	tmp, err := os.MkdirTemp(i.Dir, ".tmp-")
	if err != nil {
		return "", fmt.Errorf("временный каталог: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	download := filepath.Join(tmp, "asset.download")
	// Прогресс — только вложения: файл сумм мал. При любой ошибке ниже полоса стирается
	// до того, как вызывающий напечатает ошибку.
	var rep *progress.Reporter
	installed := false
	defer func() {
		if !installed && rep != nil {
			rep.Abort()
		}
	}()
	watch := func(total int64) io.Writer {
		if rep == nil {
			rep = progress.Start(i.log(), progress.Options{Name: t.Name, Version: t.Version, Total: total, TTY: i.TTY})
		} else {
			rep.Restart(total)
		}
		return rep
	}
	gotAsset, err := i.fetch(ctx, t, r.Asset, maxFileSize, func() (io.Writer, error) {
		return os.Create(download) //nolint:gosec // путь внутри временного каталога
	}, watch)
	if err != nil {
		return "", err
	}
	if gotAsset != wantAsset {
		return "", &VerifyError{What: fmt.Sprintf("вложение %s (%s %s)", r.Asset, t.Name, t.Version), Want: wantAsset, Got: gotAsset}
	}

	// 3. Бинарник, затем .verified: каталог версии содержит только их.
	tmpBin := filepath.Join(tmp, t.Name)
	if r.Format == "binary" {
		err = os.Rename(download, tmpBin)
		if err == nil {
			err = os.Chmod(tmpBin, 0o755) //nolint:gosec // бинарник должен быть исполняемым
		}
	} else {
		err = extract(r.Format, download, r.Binary, tmpBin)
		if err == nil {
			err = os.Remove(download)
		}
	}
	if err != nil {
		return "", fmt.Errorf("вложение %s (%s %s): %w", r.Asset, t.Name, t.Version, err)
	}
	if err := os.WriteFile(filepath.Join(tmp, verifiedFile), []byte(verifiedContent(t, r, gotAsset)), 0o600); err != nil {
		return "", fmt.Errorf("запись %s: %w", verifiedFile, err)
	}

	// 4. Атомарная замена. Каталог инструментов принадлежит одному пользователю;
	// 0755 вместо 0700 от MkdirTemp — как у обычного каталога с бинарниками.
	if err := os.Chmod(tmp, 0o755); err != nil { //nolint:gosec // каталог с исполняемым бинарником
		return "", fmt.Errorf("права каталога: %w", err)
	}
	if err := i.place(tmp, target, t, r); err != nil {
		return "", err
	}
	installed = true
	rep.Done()
	return bin, nil
}

// Installed сообщает без сети, стоит ли проверенный бинарник инструмента:
// файл на месте, а .verified совпадает с манифестом. Для инструмента
// без бинарника под платформу — false.
func (i *Installer) Installed(t Tool) bool {
	if t.checkPathParts() != nil || i.Dir == "" {
		return false
	}
	goos, goarch := i.platform()
	r, err := t.Resolve(goos, goarch)
	if err != nil || r.FromSource {
		return false
	}
	return verified(filepath.Join(i.Dir, t.Name, t.Version), t, r)
}

// place переименовывает готовый tmp в target под блокировкой <dir>/<имя>/.lock.
// Если target уже проверен (его поставила параллельная задача), используется он.
// Устаревший target (другой хеш при той же версии) убирается в сторону и
// заменяется. Блокировка нужна для этого случая: без неё задача могла бы
// убрать свежий каталог соседа, путь к которому тот уже вернул.
// Блокировка держится миллисекунды: скачивание идёт до неё.
func (i *Installer) place(tmp, target string, t Tool, r Resolved) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("каталог инструмента: %w", err)
	}
	unlock, err := lock(filepath.Join(filepath.Dir(target), ".lock"), i.Dir)
	if err != nil {
		return err
	}
	defer unlock()
	if verified(target, t, r) {
		return nil
	}
	if _, err := os.Lstat(target); err == nil {
		old, err := os.MkdirTemp(i.Dir, ".tmp-old-")
		if err != nil {
			return fmt.Errorf("временный каталог: %w", err)
		}
		defer func() { _ = os.RemoveAll(old) }()
		if err := os.Rename(target, filepath.Join(old, "stale")); err != nil {
			return fmt.Errorf("замена устаревшего %s: %w", target, err)
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		return fmt.Errorf("установка %s %s в %s: %w", t.Name, t.Version, target, err)
	}
	return nil
}

// flock — системный вызов блокировки; подменяется в тестах.
var flock = syscall.Flock

// lock берёт исключительную блокировку flock на файл path (все поддерживаемые
// платформы — Unix). Блокировка снимается и при завершении процесса. Если
// файловая система dir блокировок не умеет (часть сетевых ФС), это ошибка
// с подсказкой: без блокировки замена устаревшей версии небезопасна.
func lock(path, dir string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644) //nolint:gosec // файл блокировки рядом с каталогами версий
	if err != nil {
		return nil, fmt.Errorf("блокировка: %w", err)
	}
	fd := int(f.Fd()) //nolint:gosec // дескриптор файла помещается в int
	if err := flock(fd, syscall.LOCK_EX); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOLCK) {
			return nil, fmt.Errorf("файловая система каталога инструментов %s не поддерживает блокировки; "+
				"задайте PLATFORM_CI_TOOLS_DIR на локальном диске: %w", dir, err)
		}
		return nil, fmt.Errorf("блокировка %s: %w", path, err)
	}
	return func() {
		_ = flock(fd, syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// removeStaleTmp удаляет .tmp-* старше staleTmpAge — остатки установок,
// прерванных kill -9. Ошибки не важны: это уборка, не часть установки.
func (i *Installer) removeStaleTmp() {
	entries, err := os.ReadDir(i.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < staleTmpAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(i.Dir, e.Name()))
	}
}

func verifiedContent(t Tool, r Resolved, assetSHA string) string {
	return fmt.Sprintf("checksums %s %s\nasset %s %s\n", r.ChecksumsName, t.ChecksumsSHA256, r.Asset, assetSHA)
}

// verified — бинарник на месте, а .verified записан для того же файла сумм
// и того же вложения, что требует манифест.
func verified(target string, t Tool, r Resolved) bool {
	st, err := os.Lstat(filepath.Join(target, t.Name))
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(target, verifiedFile)) //nolint:gosec // путь собран из проверенных компонентов
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 2 {
		return false
	}
	sums := strings.Fields(lines[0])
	asset := strings.Fields(lines[1])
	return len(sums) == 3 && sums[0] == "checksums" && sums[1] == r.ChecksumsName && sums[2] == t.ChecksumsSHA256 &&
		len(asset) == 3 && asset[0] == "asset" && asset[1] == r.Asset && sha256Re.MatchString(asset[2])
}

// assetSum ищет в файле сумм ровно одну строку для name: `<hex>␠␠<имя>` или `<hex>␠*<имя>`.
func assetSum(sums []byte, name string) (string, error) {
	var found []string
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if len(line) < 66 {
			continue
		}
		hexSum, sep, file := line[:64], line[64:66], line[66:]
		if (sep != "  " && sep != " *") || file != name {
			continue
		}
		found = append(found, strings.ToLower(hexSum))
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("чтение: %w", err)
	}
	switch {
	case len(found) == 0:
		return "", fmt.Errorf("нет строки для %s", name)
	case len(found) > 1:
		return "", fmt.Errorf("несколько строк для %s", name)
	case !sha256Re.MatchString(found[0]):
		return "", fmt.Errorf("строка для %s: %q — не sha256", name, found[0])
	}
	return found[0], nil
}

// fetch скачивает файл выпуска в writer от open (open вызывается на каждую
// попытку и должен начинать запись заново) и возвращает его sha256.
// Повторы — при сетевой ошибке и HTTP 5xx; при 4xx и превышении размера — нет.
// Заголовок Authorization не передаётся. watch (может быть nil) вызывается на каждую попытку
// с Content-Length ответа (-1 — неизвестен) и получает копию скачиваемых байтов.
func (i *Installer) fetch(ctx context.Context, t Tool, file string, limit int64, open func() (io.Writer, error),
	watch func(total int64) io.Writer,
) (string, error) {
	base := i.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	u := strings.TrimSuffix(base, "/") + "/" + t.Repo + "/releases/download/" + url.PathEscape(t.Version) + "/" + url.PathEscape(file)
	client := i.Client
	if client == nil {
		client = &http.Client{Timeout: fileTimeout}
	}
	var err error
	for attempt := range maxAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", fmt.Errorf("скачивание %s (%s): %w", file, u, ctx.Err())
			case <-time.After(retryDelay * time.Duration(attempt)):
			}
		}
		var sum string
		var retry bool
		sum, retry, err = fetchOnce(ctx, client, u, limit, open, watch)
		if err == nil {
			return sum, nil
		}
		err = fmt.Errorf("скачивание %s (%s): %w", file, u, err)
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return "", err
}

var errTooLarge = errors.New("файл больше предела")

func fetchOnce(ctx context.Context, client *http.Client, u string, limit int64, open func() (io.Writer, error),
	watch func(total int64) io.Writer,
) (sum string, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", false, fmt.Errorf("запрос: %w", err)
	}
	resp, err := client.Do(req) //nolint:gosec // адрес собран из манифеста
	if err != nil {
		return "", true, fmt.Errorf("запрос: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return "", resp.StatusCode >= 500, fmt.Errorf("сервер ответил HTTP %s: %s", resp.Status, strings.TrimSpace(string(snippet)))
	}
	if resp.ContentLength > limit {
		return "", false, fmt.Errorf("%w: %d байт больше %d", errTooLarge, resp.ContentLength, limit)
	}
	w, err := open()
	if err != nil {
		return "", false, fmt.Errorf("запись: %w", err)
	}
	h := sha256.New()
	dst := io.MultiWriter(w, h)
	if watch != nil {
		dst = io.MultiWriter(w, h, watch(resp.ContentLength))
	}
	n, copyErr := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if c, ok := w.(io.Closer); ok {
		if cerr := c.Close(); cerr != nil && copyErr == nil {
			return "", false, fmt.Errorf("запись: %w", cerr)
		}
	}
	if copyErr != nil {
		return "", true, fmt.Errorf("чтение ответа: %w", copyErr)
	}
	if n > limit {
		return "", false, fmt.Errorf("%w: больше %d байт", errTooLarge, limit)
	}
	return hex.EncodeToString(h.Sum(nil)), false, nil
}

func (i *Installer) platform() (string, string) {
	goos, goarch := i.GOOS, i.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

func (i *Installer) log() io.Writer {
	if i.Log == nil {
		return os.Stderr
	}
	return i.Log
}
