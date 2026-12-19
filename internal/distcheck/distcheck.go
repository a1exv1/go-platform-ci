// Package distcheck проверяет бинарники выпуска platform-ci в каталоге dist до публикации:
// набор файлов, checksums.txt, формат и архитектуру каждого бинарника и версию бинарника
// платформы раннера.
package distcheck

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ChecksumsFile — файл сумм в формате sha256sum.
const ChecksumsFile = "checksums.txt"

// Platform — платформа бинарника выпуска.
type Platform struct{ OS, Arch string }

// Platforms — ровно четыре платформы выпуска.
var Platforms = []Platform{
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "arm64"},
	{"darwin", "amd64"},
}

// BinaryName — имя вложения выпуска для платформы.
func BinaryName(goos, goarch string) string {
	return "platform-ci_" + goos + "_" + goarch
}

var checksumLine = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)

// Check проверяет каталог dir: в нём ровно четыре бинарника и checksums.txt, суммы сходятся,
// каждый бинарник — исполняемый файл (бит исполнения, тип файла) своей ОС и архитектуры.
// Бинарник платформы goos/goarch (платформы раннера) запускается через run, и его вывод
// должен быть равен version.
func Check(dir, version, goos, goarch string, run func(path string) (string, error)) error {
	want := map[string]Platform{}
	for _, p := range Platforms {
		want[BinaryName(p.OS, p.Arch)] = p
	}
	host := BinaryName(goos, goarch)
	if _, ok := want[host]; !ok {
		return fmt.Errorf("платформа раннера %s/%s не входит в выпуск", goos, goarch)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("каталог выпуска: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if _, ok := want[e.Name()]; !ok && e.Name() != ChecksumsFile {
			errs = append(errs, fmt.Errorf("%s: лишний файл в %s", e.Name(), dir))
		}
	}

	sums, err := readChecksums(filepath.Join(dir, ChecksumsFile))
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for name := range sums {
		if _, ok := want[name]; !ok {
			errs = append(errs, fmt.Errorf("%s: лишняя строка, такого бинарника в выпуске нет", name))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(want)) {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path) //nolint:gosec // имя из списка платформ, каталог задаёт задача dist-check
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		// Бит исполнения проверяется у локального dist до публикации. Вложения выпуска режим файла
		// не хранят: после скачивания его ставит установщик.
		if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o111 == 0 {
			errs = append(errs, fmt.Errorf("%s: нет бита исполнения (%s)", name, info.Mode().Perm()))
		}
		if sum, ok := sums[name]; !ok {
			errs = append(errs, fmt.Errorf("%s: нет строки в %s", name, ChecksumsFile))
		} else if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
			errs = append(errs, fmt.Errorf("%s: sha256 %x не совпадает с %s (%s)", name, got, ChecksumsFile, sum))
		}
		if err := checkFormat(name, data, want[name]); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	out, err := run(filepath.Join(dir, host))
	if err != nil {
		return fmt.Errorf("%s version: %w", host, err)
	}
	if got := strings.TrimSpace(out); got != version {
		return fmt.Errorf("%s version = %q, ожидалась %q", host, got, version)
	}
	return nil
}

// readChecksums читает файл сумм: строки «<sha256>  <имя>», имена не повторяются.
func readChecksums(path string) (map[string]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // checksums.txt в каталоге, который задаёт задача dist-check
	if err != nil {
		return nil, fmt.Errorf("файл сумм: %w", err)
	}
	sums := map[string]string{}
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		line = strings.TrimSuffix(line, "\n")
		m := checksumLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: строка не в формате sha256sum: %q", ChecksumsFile, n, line)
		}
		if _, dup := sums[m[2]]; dup {
			return nil, fmt.Errorf("%s:%d: %s повторяется", ChecksumsFile, n, m[2])
		}
		sums[m[2]] = m[1]
	}
	return sums, nil
}

// checkFormat проверяет, что data — исполняемый файл ОС и архитектуры p.
func checkFormat(name string, data []byte, p Platform) error {
	switch p.OS {
	case "linux":
		f, err := elf.NewFile(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s: не ELF: %w", name, err)
		}
		want, ok := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[p.Arch]
		if !ok {
			return fmt.Errorf("%s: неизвестная архитектура %s", name, p.Arch)
		}
		if f.Type != elf.ET_EXEC || f.Class != elf.ELFCLASS64 || f.Machine != want {
			return fmt.Errorf("%s: ожидался ELF %s %s %s, получен %s %s %s",
				name, elf.ET_EXEC, elf.ELFCLASS64, want, f.Type, f.Class, f.Machine)
		}
	case "darwin":
		f, err := macho.NewFile(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s: не Mach-O: %w", name, err)
		}
		want, ok := map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[p.Arch]
		if !ok {
			return fmt.Errorf("%s: неизвестная архитектура %s", name, p.Arch)
		}
		if f.Type != macho.TypeExec || f.Cpu != want {
			return fmt.Errorf("%s: ожидался Mach-O %s %s, получен %s %s", name, macho.TypeExec, want, f.Type, f.Cpu)
		}
	default:
		return fmt.Errorf("%s: неизвестная ОС %s", name, p.OS)
	}
	return nil
}
