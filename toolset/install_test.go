package toolset

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	testTag     = "v1.13.0"
	testSums    = "gotestsum-1.13.0-checksums.txt"
	testAsset   = "gotestsum_1.13.0_linux_amd64.tar.gz"
	testPayload = "#!/bin/sh\necho gotestsum\n"
)

func init() { retryDelay = time.Millisecond }

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

type tarEntry struct {
	name, body, link string
	typ              byte
}

func makeTarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Mode: 0o755, Typeflag: typ, Linkname: e.link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, name, body string) []byte {
	t.Helper()
	return makeZipMode(t, name, body, 0o755)
}

func makeZipMode(t *testing.T, name, body string, mode os.FileMode) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: name, Method: zip.Deflate}
	h.SetMode(mode)
	w, err := zw.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fakeRelease — выпуск на httptest: файлы по именам, счётчик запросов по путям
// и, при необходимости, очередь кодов ответа на путь до первого успешного.
type fakeRelease struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	files  map[string][]byte
	status map[string][]int
	hits   map[string]int
	total  int
	check  func(r *http.Request)
}

func newFakeRelease(t *testing.T) *fakeRelease {
	t.Helper()
	f := &fakeRelease{t: t, files: map[string][]byte{}, status: map[string][]int{}, hits: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelease) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.total++
	f.hits[r.URL.Path]++
	var code int
	if q := f.status[r.URL.Path]; len(q) > 0 {
		code, f.status[r.URL.Path] = q[0], q[1:]
	}
	body, ok := f.files[r.URL.Path]
	check := f.check
	f.mu.Unlock()
	if check != nil {
		check(r)
	}
	if code != 0 {
		http.Error(w, "boom", code)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(body)
}

func (f *fakeRelease) path(repo, name string) string {
	return "/" + repo + "/releases/download/" + testTag + "/" + name
}

func (f *fakeRelease) put(repo, name string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[f.path(repo, name)] = body
}

// fail задаёт коды ответа на первые запросы файла name.
func (f *fakeRelease) fail(name string, codes ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[f.path("o/gotestsum", name)] = codes
}

func (f *fakeRelease) count(repo, name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[f.path(repo, name)]
}

func (f *fakeRelease) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.total
}

// release публикует вложение и файл сумм и возвращает запись манифеста.
func (f *fakeRelease) release(asset string, body []byte, sums string) Tool {
	f.put("o/gotestsum", asset, body)
	f.put("o/gotestsum", testSums, []byte(sums))
	return Tool{
		Name:            "gotestsum",
		Repo:            "o/gotestsum",
		Version:         testTag,
		ChecksumsSHA256: sha([]byte(sums)),
		Checksums:       "gotestsum-{{.Version}}-checksums.txt",
		Asset:           strings.Replace(asset, "1.13.0", "{{.Version}}", 1),
		Binary:          "gotestsum",
		GoPackage:       "gotest.tools/gotestsum",
	}
}

func sumsFor(name string, body []byte) string {
	return fmt.Sprintf("%s  other.tar.gz\n%s  %s\n", strings.Repeat("0", 64), sha(body), name)
}

func (f *fakeRelease) installer(dir string) *Installer {
	return &Installer{Dir: dir, BaseURL: f.srv.URL, Client: f.srv.Client(), GOOS: "linux", GOARCH: "amd64", Log: &bytes.Buffer{}}
}

func okTool(t *testing.T, f *fakeRelease) Tool {
	t.Helper()
	body := makeTarGz(t, tarEntry{name: "LICENSE", body: "mit"}, tarEntry{name: "gotestsum", body: testPayload})
	return f.release(testAsset, body, sumsFor(testAsset, body))
}

func TestInstallOK(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	dir := t.TempDir()
	in := f.installer(dir)
	got, err := in.Install(context.Background(), tool)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "gotestsum", "v1.13.0", "gotestsum")
	if got != want {
		t.Fatalf("путь %q, ожидался %q", got, want)
	}
	st, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("бинарник не исполняемый: %v", st.Mode())
	}
	if b, _ := os.ReadFile(got); string(b) != testPayload {
		t.Fatalf("содержимое %q", b)
	}
	v, err := os.ReadFile(filepath.Join(dir, "gotestsum", "v1.13.0", ".verified"))
	if err != nil {
		t.Fatal(err)
	}
	asset := f.files[f.path("o/gotestsum", testAsset)]
	for _, h := range []string{tool.ChecksumsSHA256, sha(asset)} {
		if !strings.Contains(string(v), h) {
			t.Fatalf(".verified без %s:\n%s", h, v)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "gotestsum", "v1.13.0"))
	if len(entries) != 2 {
		t.Fatalf("в каталоге версии лишнее: %v", entries)
	}
	// Вне терминала — строка начала и строка итога, без управляющих символов.
	log := in.Log.(*bytes.Buffer).String()
	if !doneLogRe.MatchString(log) {
		t.Fatalf("лог %q", log)
	}
}

// doneLogRe — вывод скачивания gotestsum вне терминала: строка начала с размером и строка итога.
var doneLogRe = regexp.MustCompile(`^platform-ci tool: скачиваю gotestsum v1\.13\.0, 0\.0 МБ\n` +
	`platform-ci tool: gotestsum v1\.13\.0 — скачан и проверен, 0\.0 МБ, [0-9]+\.[0-9] с\n$`)

func TestInstallProgressTTY(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	in := f.installer(t.TempDir())
	in.TTY = true
	if _, err := in.Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	log := in.Log.(*bytes.Buffer).String()
	// Полоса начинается с очистки строки, итог заменяет её и завершается переводом строки.
	re := regexp.MustCompile(`^\r\x1b\[Kgotestsum v1\.13\.0  0\.0/0\.0 МБ +[0-9]+%(\r\x1b\[K[^\n]*)*` +
		`\r\x1b\[Kplatform-ci tool: gotestsum v1\.13\.0 — скачан и проверен, 0\.0 МБ, [0-9.]+ с\n$`)
	if !re.MatchString(log) {
		t.Fatalf("лог %q", log)
	}
	if strings.Count(log, "\n") != 1 {
		t.Fatalf("в терминале — одна строка: %q", log)
	}
}

func TestInstallAbortClearsProgress(t *testing.T) {
	for _, tty := range []bool{false, true} {
		f := newFakeRelease(t)
		body := makeTarGz(t, tarEntry{name: "gotestsum", body: testPayload})
		tool := f.release(testAsset, body, fmt.Sprintf("%s  %s\n", strings.Repeat("b", 64), testAsset))
		in := f.installer(t.TempDir())
		in.TTY = tty
		_, err := in.Install(context.Background(), tool)
		if err == nil {
			t.Fatal("ожидалась ошибка")
		}
		log := in.Log.(*bytes.Buffer).String()
		if strings.Contains(log, "скачан и проверен") {
			t.Fatalf("tty=%v: итог при ошибке: %q", tty, log)
		}
		if tty && !strings.HasSuffix(log, "\r\x1b[K") {
			t.Fatalf("полоса не стёрта перед ошибкой: %q", log)
		}
		if !tty && log != "platform-ci tool: скачиваю gotestsum v1.13.0, 0.0 МБ\n" {
			t.Fatalf("лог %q", log)
		}
	}
}

func TestInstallBrokenConnection(t *testing.T) {
	// Сервер обещает больше, чем отдаёт: обрыв посреди тела, все попытки.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, testSums) {
			_, _ = w.Write([]byte(sumsFor(testAsset, []byte("x"))))
			return
		}
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("partial"))
	}))
	defer srv.Close()
	tool := newFakeRelease(t).release(testAsset, []byte("x"), sumsFor(testAsset, []byte("x")))
	var log bytes.Buffer
	in := &Installer{Dir: t.TempDir(), BaseURL: srv.URL, Client: srv.Client(), GOOS: "linux", GOARCH: "amd64", Log: &log, TTY: true}
	old := retryDelay
	retryDelay = time.Millisecond
	defer func() { retryDelay = old }()
	_, err := in.Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "чтение ответа") {
		t.Fatalf("ошибка %v", err)
	}
	if !strings.HasSuffix(log.String(), "\r\x1b[K") {
		t.Fatalf("полоса не стёрта: %q", log.String())
	}
}

func TestInstallZipAndBinary(t *testing.T) {
	f := newFakeRelease(t)
	dir := t.TempDir()
	zbody := makeZip(t, "gotestsum", testPayload)
	tool := f.release("gotestsum_1.13.0_linux_amd64.zip", zbody, sumsFor("gotestsum_1.13.0_linux_amd64.zip", zbody))
	p, err := f.installer(dir).Install(context.Background(), tool)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != testPayload {
		t.Fatalf("zip: содержимое %q", b)
	}

	dir = t.TempDir()
	raw := []byte(testPayload)
	tool = f.release("gotestsum_1.13.0_linux_amd64", raw, sumsFor("gotestsum_1.13.0_linux_amd64", raw))
	tool.Binary = ""
	p, err = f.installer(dir).Install(context.Background(), tool)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("binary: %v %v", st, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(p)); len(entries) != 2 {
		t.Fatalf("binary: в каталоге версии лишнее: %v", entries)
	}
}

func TestInstallCachedNoNetwork(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	dir := t.TempDir()
	if _, err := f.installer(dir).Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	before := f.requests()
	in := f.installer(dir)
	in.BaseURL = "http://127.0.0.1:1" // сети нет
	in.TTY = true
	p, err := in.Install(context.Background(), tool)
	if err != nil {
		t.Fatal(err)
	}
	if log := in.Log.(*bytes.Buffer).String(); log != "" {
		t.Fatalf("повторная установка печатает %q", log)
	}
	if n := f.requests() - before; n != 0 {
		t.Fatalf("повторная установка сделала %d запросов", n)
	}
	if p != filepath.Join(dir, "gotestsum", "v1.13.0", "gotestsum") {
		t.Fatalf("путь %q", p)
	}
}

func assertNoToolDir(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "gotestsum")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("каталог инструмента создан: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("остался временный каталог %s", e.Name())
		}
	}
}

func TestChecksumsFileMismatch(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	want := strings.Repeat("a", 64)
	got := tool.ChecksumsSHA256
	tool.ChecksumsSHA256 = want
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("ожидалась VerifyError, получено %v", err)
	}
	msg := err.Error()
	for _, s := range []string{"файл сумм", "gotestsum v1.13.0", want, got} {
		if !strings.Contains(msg, s) {
			t.Fatalf("в ошибке нет %q: %s", s, msg)
		}
	}
	if n := f.count("o/gotestsum", testAsset); n != 0 {
		t.Fatalf("вложение запрошено %d раз", n)
	}
	assertNoToolDir(t, dir)
}

func TestAssetMismatch(t *testing.T) {
	f := newFakeRelease(t)
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: testPayload})
	tool := f.release(testAsset, body, fmt.Sprintf("%s  %s\n", strings.Repeat("b", 64), testAsset))
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("ожидалась VerifyError, получено %v", err)
	}
	if !strings.Contains(err.Error(), sha(body)) || !strings.Contains(err.Error(), testAsset) {
		t.Fatalf("ошибка без хеша или имени: %v", err)
	}
	assertNoToolDir(t, dir)
}

func TestAssetLineMissing(t *testing.T) {
	f := newFakeRelease(t)
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: testPayload})
	tool := f.release(testAsset, body, sumsFor("gotestsum_1.13.0_darwin_arm64.tar.gz", body))
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "нет строки") {
		t.Fatalf("ожидалась ошибка «нет строки», получено %v", err)
	}
	assertNoToolDir(t, dir)
}

func TestAssetLineDuplicate(t *testing.T) {
	f := newFakeRelease(t)
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: testPayload})
	sums := fmt.Sprintf("%s  %s\n%s *%s\n", sha(body), testAsset, sha(body), testAsset)
	tool := f.release(testAsset, body, sums)
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "несколько строк") {
		t.Fatalf("ожидалась ошибка «несколько строк», получено %v", err)
	}
	assertNoToolDir(t, dir)
}

func TestBinaryStarForm(t *testing.T) {
	f := newFakeRelease(t)
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: testPayload})
	tool := f.release(testAsset, body, fmt.Sprintf("%s *%s\n", sha(body), testAsset))
	if _, err := f.installer(t.TempDir()).Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
}

func TestNotFoundNoRetry(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	f.mu.Lock()
	delete(f.files, f.path("o/gotestsum", testSums))
	f.mu.Unlock()
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), testSums) {
		t.Fatalf("ожидалась ошибка 404 с именем файла, получено %v", err)
	}
	if n := f.count("o/gotestsum", testSums); n != 1 {
		t.Fatalf("404 запрошен %d раз", n)
	}
	assertNoToolDir(t, dir)
}

func TestServerErrorRetried(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	f.fail(testAsset, 500, 502)
	if _, err := f.installer(t.TempDir()).Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	if n := f.count("o/gotestsum", testAsset); n != 3 {
		t.Fatalf("вложение запрошено %d раз, ожидалось 3", n)
	}
}

func TestServerErrorGivesUp(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	f.fail(testAsset, 500, 500, 500, 500)
	_, err := f.installer(t.TempDir()).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("ожидалась ошибка 500, получено %v", err)
	}
	if n := f.count("o/gotestsum", testAsset); n != 3 {
		t.Fatalf("вложение запрошено %d раз, ожидалось 3", n)
	}
}

func TestUnsafeArchive(t *testing.T) {
	cases := map[string][]tarEntry{
		"dotdot":  {{name: "../x", body: "evil"}, {name: "gotestsum", body: testPayload}},
		"abs":     {{name: "/abs", body: "evil"}, {name: "gotestsum", body: testPayload}},
		"symlink": {{name: "gotestsum", typ: tar.TypeSymlink, link: "/bin/sh"}},
		"hardlnk": {{name: "gotestsum", typ: tar.TypeLink, link: "LICENSE"}},
		"dir":     {{name: "gotestsum", typ: tar.TypeDir}},
		"missing": {{name: "other", body: testPayload}},
		"twice":   {{name: "gotestsum", body: testPayload}, {name: "./gotestsum", body: "x"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeRelease(t)
			body := makeTarGz(t, entries...)
			tool := f.release(testAsset, body, sumsFor(testAsset, body))
			root := t.TempDir()
			dir := filepath.Join(root, "tools")
			if _, err := f.installer(dir).Install(context.Background(), tool); err == nil {
				t.Fatal("ожидалась ошибка")
			}
			assertNoToolDir(t, dir)
			entries, _ := os.ReadDir(root)
			if len(entries) != 1 || entries[0].Name() != "tools" {
				t.Fatalf("вне каталога появились файлы: %v", entries)
			}
			if _, err := os.Lstat("/abs"); err == nil {
				t.Fatal("создан /abs")
			}
		})
	}
}

func TestUnsafeZip(t *testing.T) {
	old := maxFileSize
	t.Cleanup(func() { maxFileSize = old })
	big := strings.Repeat("x", 64<<10)
	cases := map[string]struct {
		body []byte
		want string
	}{
		"dotdot":  {makeZip(t, "../gotestsum", testPayload), "небезопасный путь"},
		"symlink": {makeZipMode(t, "gotestsum", "/bin/sh", os.ModeSymlink|0o777), "не обычный файл"},
		"toobig":  {makeZip(t, "gotestsum", big), "больше"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			maxFileSize = old
			if name == "toobig" {
				maxFileSize = int64(len(c.body)) + 1 // само вложение проходит, элемент — нет
			}
			f := newFakeRelease(t)
			asset := "gotestsum_1.13.0_linux_amd64.zip"
			tool := f.release(asset, c.body, sumsFor(asset, c.body))
			dir := t.TempDir()
			_, err := f.installer(dir).Install(context.Background(), tool)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("ожидалась ошибка «%s», получено %v", c.want, err)
			}
			assertNoToolDir(t, dir)
		})
	}
}

func TestUnsafeToolPathParts(t *testing.T) {
	f := newFakeRelease(t)
	base := okTool(t, f)
	for _, mod := range []func(*Tool){
		func(tl *Tool) { tl.Name = "../x" },
		func(tl *Tool) { tl.Name = "" },
		func(tl *Tool) { tl.Version = "../v1.13.0" },
		func(tl *Tool) { tl.Version = "v1/../../x" },
	} {
		tool := base
		mod(&tool)
		dir := t.TempDir()
		if _, err := f.installer(dir).Install(context.Background(), tool); err == nil {
			t.Fatalf("%s %s: ожидалась ошибка", tool.Name, tool.Version)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("%s %s: в каталоге появились файлы: %v", tool.Name, tool.Version, entries)
		}
	}
	if f.requests() != 0 {
		t.Fatalf("запросов %d, ожидалось 0", f.requests())
	}
}

func TestStaleTmpRemoved(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	dir := t.TempDir()
	oldTmp := filepath.Join(dir, ".tmp-123")
	oldOld := filepath.Join(dir, ".tmp-old-456")
	fresh := filepath.Join(dir, ".tmp-789")
	for _, d := range []string{oldTmp, oldOld, fresh} {
		if err := os.MkdirAll(filepath.Join(d, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	for _, d := range []string{oldTmp, oldOld} {
		if err := os.Chtimes(d, past, past); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.installer(dir).Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{oldTmp, oldOld} {
		if _, err := os.Stat(d); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s не удалён: %v", d, err)
		}
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("свежий %s удалён: %v", fresh, err)
	}
}

func TestSizeLimit(t *testing.T) {
	old := maxFileSize
	t.Cleanup(func() { maxFileSize = old })

	// Член архива больше лимита (сам архив сжат и меньше).
	f := newFakeRelease(t)
	big := strings.Repeat("x", 64<<10)
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: big})
	maxFileSize = int64(len(body)) + 1
	tool := f.release(testAsset, body, sumsFor(testAsset, body))
	dir := t.TempDir()
	_, err := f.installer(dir).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "больше") {
		t.Fatalf("ожидалась ошибка размера, получено %v", err)
	}
	assertNoToolDir(t, dir)

	// Само вложение больше лимита.
	maxFileSize = 16
	raw := []byte(big)
	tool = f.release("gotestsum_1.13.0_linux_amd64", raw, sumsFor("gotestsum_1.13.0_linux_amd64", raw))
	tool.Binary = ""
	_, err = f.installer(dir).Install(context.Background(), tool)
	if err == nil || !strings.Contains(err.Error(), "больше") {
		t.Fatalf("ожидалась ошибка размера, получено %v", err)
	}
	assertNoToolDir(t, dir)
}

func TestHashChangedSameVersion(t *testing.T) {
	f := newFakeRelease(t)
	dir := t.TempDir()
	old := okTool(t, f)
	if _, err := f.installer(dir).Install(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	// Перевыпуск: та же версия, новое вложение и новый файл сумм.
	newPayload := "#!/bin/sh\necho v2\n"
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: newPayload})
	tool := f.release(testAsset, body, sumsFor(testAsset, body))
	if tool.ChecksumsSHA256 == old.ChecksumsSHA256 {
		t.Fatal("хеш файла сумм не сменился")
	}
	p, err := f.installer(dir).Install(context.Background(), tool)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != newPayload {
		t.Fatalf("не переустановлен: %q", b)
	}
	v, _ := os.ReadFile(filepath.Join(filepath.Dir(p), ".verified"))
	if !strings.Contains(string(v), tool.ChecksumsSHA256) {
		t.Fatalf(".verified не обновлён:\n%s", v)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("остался временный каталог %s", e.Name())
		}
	}
}

func TestConcurrentInstall(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	dir := t.TempDir()
	const n = 8
	paths := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			paths[i], errs[i] = f.installer(dir).Install(context.Background(), tool)
		}()
	}
	close(start)
	wg.Wait()
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("горутина %d: %v", i, errs[i])
		}
		if paths[i] != paths[0] {
			t.Fatalf("пути различаются: %q и %q", paths[i], paths[0])
		}
	}
	if b, _ := os.ReadFile(paths[0]); string(b) != testPayload {
		t.Fatalf("содержимое %q", b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("остался временный каталог %s", e.Name())
		}
	}
}

// TestConcurrentReinstall — перевыпуск той же версии и параллельная установка:
// после первого успешного Install путь к бинарнику больше не пропадает.
func TestConcurrentReinstall(t *testing.T) {
	f := newFakeRelease(t)
	dir := t.TempDir()
	if _, err := f.installer(dir).Install(context.Background(), okTool(t, f)); err != nil {
		t.Fatal(err)
	}
	newPayload := "#!/bin/sh\necho v2\n"
	body := makeTarGz(t, tarEntry{name: "gotestsum", body: newPayload})
	tool := f.release(testAsset, body, sumsFor(testAsset, body))
	bin := filepath.Join(dir, "gotestsum", "v1.13.0", "gotestsum")

	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	var done sync.WaitGroup
	var firstOK sync.Once
	okCh := make(chan struct{})
	stop := make(chan struct{})
	var missing int
	done.Add(1)
	go func() { // наблюдатель: после первого успеха путь существует всегда
		defer done.Done()
		<-okCh
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := os.Lstat(bin); err != nil {
				missing++
			}
		}
	}()
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, errs[i] = f.installer(dir).Install(context.Background(), tool); errs[i] == nil {
				firstOK.Do(func() { close(okCh) })
			}
		}()
	}
	close(start)
	wg.Wait()
	firstOK.Do(func() { close(okCh) })
	close(stop)
	done.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("горутина %d: %v", i, err)
		}
	}
	if missing != 0 {
		t.Fatalf("бинарник пропадал %d раз после успешной установки", missing)
	}
	if b, _ := os.ReadFile(bin); string(b) != newPayload {
		t.Fatalf("не переустановлен: %q", b)
	}
}

func TestLockUnsupported(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOLCK} {
		t.Run(errno.Error(), func(t *testing.T) {
			old := flock
			flock = func(int, int) error { return errno }
			t.Cleanup(func() { flock = old })
			f := newFakeRelease(t)
			dir := t.TempDir()
			_, err := f.installer(dir).Install(context.Background(), okTool(t, f))
			want := "файловая система каталога инструментов " + dir + " не поддерживает блокировки; задайте PLATFORM_CI_TOOLS_DIR на локальном диске"
			if err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, errno) {
				t.Fatalf("ожидалась ошибка «%s», получено %v", want, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "gotestsum", "v1.13.0")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("каталог версии создан: %v", err)
			}
		})
	}
}

func TestCommandFromSource(t *testing.T) {
	tools, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	gv, _ := Find(tools, "govulncheck")
	var log bytes.Buffer
	in := &Installer{Dir: t.TempDir(), BaseURL: "http://127.0.0.1:1", GOOS: "linux", GOARCH: "amd64", Log: &log}
	cmd, err := in.Command(context.Background(), gv, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"go", "run", "golang.org/x/vuln/cmd/govulncheck@v1.11.0"}; !slices.Equal(cmd, want) {
		t.Fatalf("команда %q, ожидалась %q", cmd, want)
	}
	wantLog := "platform-ci tool: собираю govulncheck v1.11.0 из исходников, это займёт минуты\n" +
		"platform-ci tool: govulncheck v1.11.0 — go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 (у инструмента нет выпусков с бинарниками)\n"
	if log.String() != wantLog {
		t.Fatalf("лог %q", log.String())
	}
	if _, err := in.Install(context.Background(), gv); !errors.Is(err, ErrFromSource) {
		t.Fatalf("Install: ожидалась ErrFromSource, получено %v", err)
	}

	log.Reset()
	gts, _ := Find(tools, "gotestsum")
	cmd, err = in.Command(context.Background(), gts, "v1.12.0")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"go", "run", "gotest.tools/gotestsum@v1.12.0"}; !slices.Equal(cmd, want) {
		t.Fatalf("команда %q, ожидалась %q", cmd, want)
	}
	wantLog = "platform-ci tool: собираю gotestsum v1.12.0 из исходников, это займёт минуты\n" +
		"platform-ci tool: gotestsum v1.12.0 — go run gotest.tools/gotestsum@v1.12.0 (версия перекрыта флагом --version)\n"
	if log.String() != wantLog {
		t.Fatalf("лог %q", log.String())
	}

	// Нет вложения для платформы.
	log.Reset()
	none := gts
	none.Platforms = map[string]PlatformOverride{"darwin/amd64": {None: true}}
	in.GOOS, in.GOARCH = "darwin", "amd64"
	cmd, err = in.Command(context.Background(), none, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"go", "run", "gotest.tools/gotestsum@v1.13.0"}; !slices.Equal(cmd, want) {
		t.Fatalf("команда %q", cmd)
	}
	if !strings.Contains(log.String(), "(нет вложения для darwin/amd64)") {
		t.Fatalf("лог %q", log.String())
	}
}

func TestCommandBinary(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	in := f.installer(t.TempDir())
	cmd, err := in.Command(context.Background(), tool, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd) != 1 || cmd[0] != filepath.Join(in.Dir, "gotestsum", "v1.13.0", "gotestsum") {
		t.Fatalf("команда %q", cmd)
	}
}

func TestNoTokenSent(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret")
	t.Setenv("GITHUB_TOKEN", "secret")
	f := newFakeRelease(t)
	var bad []string
	var mu sync.Mutex
	f.check = func(r *http.Request) {
		if h := r.Header.Get("Authorization"); h != "" {
			mu.Lock()
			bad = append(bad, r.URL.Path+": "+h)
			mu.Unlock()
		}
	}
	tool := okTool(t, f)
	if _, err := f.installer(t.TempDir()).Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	if f.requests() != 2 {
		t.Fatalf("запросов %d, ожидалось 2", f.requests())
	}
	if len(bad) > 0 {
		t.Fatalf("передан заголовок Authorization: %v", bad)
	}
}

func TestInstalled(t *testing.T) {
	f := newFakeRelease(t)
	tool := okTool(t, f)
	dir := t.TempDir()
	in := f.installer(dir)
	if in.Installed(tool) {
		t.Fatal("до установки Installed = true")
	}
	if _, err := in.Install(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	if !in.Installed(tool) {
		t.Fatal("после установки Installed = false")
	}
	// Перевыпуск: другой хеш файла сумм при той же версии — не установлен.
	stale := tool
	stale.ChecksumsSHA256 = strings.Repeat("a", 64)
	if in.Installed(stale) {
		t.Fatal("Installed = true при другом checksums_sha256")
	}
	tools, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	gv, _ := Find(tools, "govulncheck")
	if in.Installed(gv) {
		t.Fatal("Installed = true для инструмента только из исходников")
	}
	bad := tool
	bad.Name = "../x"
	if in.Installed(bad) {
		t.Fatal("Installed = true для небезопасного имени")
	}
}
