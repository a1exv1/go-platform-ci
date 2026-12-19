package distcheck

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Крошечная программа собирается один раз под четыре платформы на весь пакет тестов.
var (
	buildOnce sync.Once
	buildDir  string
	buildErr  error
)

func builtBinaries(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		buildDir, buildErr = os.MkdirTemp("", "distcheck-bin-")
		if buildErr != nil {
			return
		}
		src := filepath.Join(buildDir, "src")
		if buildErr = os.MkdirAll(src, 0o755); buildErr != nil {
			return
		}
		if buildErr = os.WriteFile(filepath.Join(src, "go.mod"), []byte("module tiny\n\ngo 1.26\n"), 0o644); buildErr != nil {
			return
		}
		if buildErr = os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); buildErr != nil {
			return
		}
		for _, p := range Platforms {
			cmd := exec.Command("go", "build", "-trimpath", "-o", filepath.Join(buildDir, BinaryName(p.OS, p.Arch)), ".")
			cmd.Dir = src
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+p.OS, "GOARCH="+p.Arch, "GOFLAGS=")
			if out, err := cmd.CombinedOutput(); err != nil {
				buildErr = fmt.Errorf("go build %s/%s: %w\n%s", p.OS, p.Arch, err, out)
				return
			}
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return buildDir
}

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		_ = os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

// distDir копирует четыре бинарника в новый каталог; rename задаёт подмену: имя в dist → имя исходного файла.
func distDir(t *testing.T, rename map[string]string) string {
	t.Helper()
	src := builtBinaries(t)
	dir := t.TempDir()
	var sums strings.Builder
	for _, p := range Platforms {
		name := BinaryName(p.OS, p.Arch)
		from := name
		if r, ok := rename[name]; ok {
			from = r
		}
		data, err := os.ReadFile(filepath.Join(src, from))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	if err := os.WriteFile(filepath.Join(dir, ChecksumsFile), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runPrints(v string) func(string) (string, error) {
	return func(string) (string, error) { return v + "\n", nil }
}

func wantErr(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("ошибки нет, ждали %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("в ошибке %q нет %q", err, p)
		}
	}
}

func TestDistCheckOK(t *testing.T) {
	dir := distDir(t, nil)
	var ran []string
	run := func(path string) (string, error) {
		ran = append(ran, filepath.Base(path))
		return "v1.2.3\n", nil
	}
	for _, p := range Platforms {
		ran = nil
		if err := Check(dir, "v1.2.3", p.OS, p.Arch, run); err != nil {
			t.Fatalf("%s/%s: %v", p.OS, p.Arch, err)
		}
		if want := BinaryName(p.OS, p.Arch); len(ran) != 1 || ran[0] != want {
			t.Fatalf("%s/%s: запущены %q, want [%s]", p.OS, p.Arch, ran, want)
		}
	}
}

func TestDistCheckWrongArch(t *testing.T) {
	cases := []struct{ name, from, want, got string }{
		{"platform-ci_linux_amd64", "platform-ci_linux_arm64", "EM_X86_64", "EM_AARCH64"},
		{"platform-ci_darwin_arm64", "platform-ci_darwin_amd64", "CpuArm64", "CpuAmd64"},
		{"platform-ci_darwin_amd64", "platform-ci_linux_amd64", "Mach-O", "platform-ci_darwin_amd64"},
	}
	for _, c := range cases {
		dir := distDir(t, map[string]string{c.name: c.from})
		// Раннер — linux/arm64: подменённый файл проверяется по формату, а не запуском.
		wantErr(t, Check(dir, "v1.2.3", "linux", "arm64", runPrints("v1.2.3")), c.name, c.want, c.got)
	}
}

func TestDistCheckExtraFile(t *testing.T) {
	dir := distDir(t, nil)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "notes.txt")
}

func TestDistCheckExtraLine(t *testing.T) {
	dir := distDir(t, nil)
	f, err := os.OpenFile(filepath.Join(dir, ChecksumsFile), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "%s  platform-ci_windows_amd64\n", strings.Repeat("0", 64))
	_ = f.Close()
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "platform-ci_windows_amd64")
}

func TestDistCheckMissingLine(t *testing.T) {
	dir := distDir(t, nil)
	path := filepath.Join(dir, ChecksumsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	if err := os.WriteFile(path, []byte(strings.Join(lines[1:], "")), 0o644); err != nil {
		t.Fatal(err)
	}
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "platform-ci_linux_amd64")
}

func TestDistCheckChecksumMismatch(t *testing.T) {
	dir := distDir(t, nil)
	if err := os.WriteFile(filepath.Join(dir, "platform-ci_darwin_amd64"), []byte("подмена"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "platform-ci_darwin_amd64", "sha256")
}

func TestDistCheckWrongVersion(t *testing.T) {
	dir := distDir(t, nil)
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.4")), "v1.2.3", "v1.2.4")
}

func TestDistCheckRunError(t *testing.T) {
	dir := distDir(t, nil)
	run := func(string) (string, error) { return "", fmt.Errorf("exec format error") }
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", run), "exec format error")
}

func TestDistCheckUnknownRunner(t *testing.T) {
	dir := distDir(t, nil)
	wantErr(t, Check(dir, "v1.2.3", "windows", "amd64", runPrints("v1.2.3")), "windows/amd64")
}

// replaceBinary заменяет бинарник name в dir на data и пересчитывает его строку в checksums.txt,
// чтобы проверка дошла до формата файла.
func replaceBinary(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, p := range Platforms {
		n := BinaryName(p.OS, p.Arch)
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), n)
	}
	if err := os.WriteFile(filepath.Join(dir, ChecksumsFile), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeChecksums(t *testing.T, dir string, edit func(string) string) {
	t.Helper()
	path := filepath.Join(dir, ChecksumsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(edit(string(data))), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestDistCheckWrongELFType — разделяемая библиотека (ET_DYN) и объектный файл (ET_REL) вместо
// исполняемого: e_type (смещение 16, little-endian) в настоящем бинарнике заменён.
func TestDistCheckWrongELFType(t *testing.T) {
	for _, typ := range []elf.Type{elf.ET_DYN, elf.ET_REL} {
		dir := distDir(t, nil)
		data, err := os.ReadFile(filepath.Join(dir, "platform-ci_linux_amd64"))
		if err != nil {
			t.Fatal(err)
		}
		binary.LittleEndian.PutUint16(data[16:], uint16(typ))
		replaceBinary(t, dir, "platform-ci_linux_amd64", data)
		wantErr(t, Check(dir, "v1.2.3", "darwin", "arm64", runPrints("v1.2.3")), "platform-ci_linux_amd64", "ET_EXEC", typ.String())
	}
}

func TestDistCheckGarbage(t *testing.T) {
	for _, name := range []string{"platform-ci_linux_arm64", "platform-ci_darwin_amd64"} {
		dir := distDir(t, nil)
		replaceBinary(t, dir, name, []byte("не бинарник"))
		want := map[bool]string{true: "не ELF", false: "не Mach-O"}[strings.Contains(name, "linux")]
		wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), name, want)
	}
}

func TestDistCheckNotExecutable(t *testing.T) {
	dir := distDir(t, nil)
	if err := os.Chmod(filepath.Join(dir, "platform-ci_darwin_arm64"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "platform-ci_darwin_arm64", "бита исполнения")
}

func TestDistCheckMalformedLine(t *testing.T) {
	dir := distDir(t, nil)
	writeChecksums(t, dir, func(s string) string {
		return strings.Replace(s, "  platform-ci_linux_amd64", " platform-ci_linux_amd64", 1)
	})
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "checksums.txt:", "не в формате sha256sum")
}

func TestDistCheckDuplicateLine(t *testing.T) {
	dir := distDir(t, nil)
	writeChecksums(t, dir, func(s string) string { return s + strings.SplitAfter(s, "\n")[0] })
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "повторяется")
}

func TestDistCheckNoChecksums(t *testing.T) {
	dir := distDir(t, nil)
	if err := os.Remove(filepath.Join(dir, ChecksumsFile)); err != nil {
		t.Fatal(err)
	}
	wantErr(t, Check(dir, "v1.2.3", "linux", "amd64", runPrints("v1.2.3")), "файл сумм", ChecksumsFile)
}

func TestCheckFormatUnknownArch(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		data, err := os.ReadFile(filepath.Join(builtBinaries(t), BinaryName(goos, "amd64")))
		if err != nil {
			t.Fatal(err)
		}
		wantErr(t, checkFormat("x", data, Platform{goos, "386"}), "неизвестная архитектура 386")
	}
}
