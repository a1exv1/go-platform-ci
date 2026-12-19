package toolset

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// extract достаёт из архива src (tar.gz или zip) один элемент member и пишет
// его в dst с правами 0755. Архив целиком отвергается, если в нём есть
// абсолютный путь или компонент «..». Элемент member должен быть обычным
// файлом (не ссылкой и не каталогом), встречаться ровно один раз и быть
// не больше maxFileSize. Остальные элементы не распаковываются.
func extract(format, src, member, dst string) error {
	switch format {
	case "tar.gz":
		return extractTarGz(src, member, dst)
	case "zip":
		return extractZip(src, member, dst)
	default:
		return fmt.Errorf("формат %q не архив", format)
	}
}

func extractTarGz(src, member, dst string) error {
	f, err := os.Open(src) //nolint:gosec // путь внутри временного каталога
	if err != nil {
		return fmt.Errorf("архив: %w", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	tr := tar.NewReader(gz)
	want := path.Clean(member)
	found := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		if err := checkMemberPath(h.Name); err != nil {
			return err
		}
		if path.Clean(h.Name) != want {
			continue
		}
		if found {
			return fmt.Errorf("элемент %s встречается в архиве несколько раз", member)
		}
		found = true
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("элемент %s — не обычный файл (тип %q)", member, h.Typeflag)
		}
		if h.Size > maxFileSize {
			return fmt.Errorf("элемент %s: %d байт больше %d", member, h.Size, maxFileSize)
		}
		if err := writeExecutable(dst, tr); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("в архиве нет элемента %s", member)
	}
	return nil
}

func extractZip(src, member, dst string) error {
	zr, err := zip.OpenReader(src)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return fmt.Errorf("zip: %w", err)
	}
	if zr == nil {
		return fmt.Errorf("zip: %w", err)
	}
	defer func() { _ = zr.Close() }()
	want := path.Clean(member)
	var match *zip.File
	for _, f := range zr.File {
		if err := checkMemberPath(f.Name); err != nil {
			return err
		}
		if path.Clean(f.Name) != want {
			continue
		}
		if match != nil {
			return fmt.Errorf("элемент %s встречается в архиве несколько раз", member)
		}
		match = f
	}
	if match == nil {
		return fmt.Errorf("в архиве нет элемента %s", member)
	}
	if !match.Mode().IsRegular() {
		return fmt.Errorf("элемент %s — не обычный файл (%v)", member, match.Mode())
	}
	if match.UncompressedSize64 > uint64(maxFileSize) { //nolint:gosec // maxFileSize положителен
		return fmt.Errorf("элемент %s: %d байт больше %d", member, match.UncompressedSize64, maxFileSize)
	}
	rc, err := match.Open()
	if err != nil {
		return fmt.Errorf("zip: %w", err)
	}
	defer func() { _ = rc.Close() }()
	return writeExecutable(dst, rc)
}

// checkMemberPath отвергает абсолютные пути и пути с компонентом «..».
func checkMemberPath(name string) error {
	if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) {
		return fmt.Errorf("небезопасный путь в архиве: %q", name)
	}
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return fmt.Errorf("небезопасный путь в архиве: %q", name)
		}
	}
	return nil
}

// writeExecutable создаёт dst (файла ещё быть не должно) и копирует в него r,
// не больше maxFileSize байт.
func writeExecutable(dst string, r io.Reader) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700) //nolint:gosec // путь внутри временного каталога
	if err != nil {
		return fmt.Errorf("запись бинарника: %w", err)
	}
	n, err := io.Copy(out, io.LimitReader(r, maxFileSize+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("запись бинарника: %w", err)
	}
	if n > maxFileSize {
		return fmt.Errorf("элемент больше %d байт", maxFileSize)
	}
	if err := os.Chmod(dst, 0o755); err != nil { //nolint:gosec // бинарник должен быть исполняемым
		return fmt.Errorf("права бинарника: %w", err)
	}
	return nil
}
