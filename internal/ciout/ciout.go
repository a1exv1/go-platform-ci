// Package ciout пишет выходные файлы задач в каталог .ci-out/ — публичный контракт platform-ci
// для адаптеров CI (ADR 0004). Значения для адаптера — файлы <задача>.env строками KEY=value:
// их содержимое адаптер GitHub дописывает в $GITHUB_OUTPUT целиком, а GitLab читает как dotenv.
package ciout

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Dir — каталог выходных файлов относительно рабочего каталога задачи.
const Dir = ".ci-out"

// MaxEnvSize — предел файла dotenv в GitLab (5 КБ).
const MaxEnvSize = 5 * 1024

var (
	keyRe   = regexp.MustCompile(`^PLATFORM_CI_[A-Z0-9_]+$`)
	valueRe = regexp.MustCompile(`^[A-Za-z0-9._:/@+=-]*$`)
)

// ValidValue сообщает, допустимо ли значение в файле *.env: одна строка без кавычек, пробелов,
// # и прочих символов, которые dotenv GitLab или $GITHUB_OUTPUT поняли бы иначе.
func ValidValue(v string) bool { return valueRe.MatchString(v) }

// WriteEnv пишет файл KEY=value в порядке kv. Недопустимое имя или значение — ошибка, файл не создаётся:
// значение не экранируется, потому что перевод строки в нём внедрил бы в $GITHUB_OUTPUT чужой ключ.
func WriteEnv(path string, kv [][2]string) error {
	var b strings.Builder
	for _, p := range kv {
		if !keyRe.MatchString(p[0]) {
			return fmt.Errorf("недопустимое имя ключа %q: нужно PLATFORM_CI_[A-Z0-9_]+", p[0])
		}
		if !ValidValue(p[1]) {
			return fmt.Errorf("недопустимое значение ключа %s: %q (разрешены A-Z a-z 0-9 . _ : / @ + = -)", p[0], p[1])
		}
		b.WriteString(p[0])
		b.WriteByte('=')
		b.WriteString(p[1])
		b.WriteByte('\n')
	}
	if b.Len() > MaxEnvSize {
		return fmt.Errorf("%s: %d байт, больше предела %d", path, b.Len(), MaxEnvSize)
	}
	return WriteFile(path, []byte(b.String()))
}

// WriteFile пишет файл атомарно (через временный файл и rename), создавая каталоги.
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("каталог %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("временный файл в %s: %w", dir, err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil { //nolint:gosec // отчёты читают адаптер и человек
		_ = os.Remove(tmp)
		return fmt.Errorf("права %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("запись %s: %w", path, err)
	}
	return nil
}

// Remove удаляет файлы задачи перед запуском; отсутствующие файлы — не ошибка.
func Remove(paths ...string) error {
	var errs []error
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
