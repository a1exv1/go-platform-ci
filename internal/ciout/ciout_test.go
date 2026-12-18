package ciout

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteEnvOK(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "image.env")
	err := WriteEnv(p, [][2]string{{"PLATFORM_CI_X", "a:b/c@sha256:0f"}, {"PLATFORM_CI_EMPTY", ""}, {"PLATFORM_CI_B", "true"}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if got, want := string(b), "PLATFORM_CI_X=a:b/c@sha256:0f\nPLATFORM_CI_EMPTY=\nPLATFORM_CI_B=true\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWriteEnvRejects(t *testing.T) {
	cases := map[string][2]string{
		"перевод строки — внедрение ключа": {"PLATFORM_CI_X", "a\nPLATFORM_CI_Y=evil"},
		"возврат каретки":                  {"PLATFORM_CI_X", "a\rb"},
		"двойная кавычка":                  {"PLATFORM_CI_X", `"a"`},
		"одинарная кавычка":                {"PLATFORM_CI_X", "'a'"},
		"пробел":                           {"PLATFORM_CI_X", "a b"},
		"комментарий":                      {"PLATFORM_CI_X", "a#b"},
		"кириллица":                        {"PLATFORM_CI_X", "ветка"},
		"пустое имя":                       {"", "a"},
		"имя без префикса":                 {"IMAGE", "a"},
		"имя строчными":                    {"PLATFORM_CI_x", "a"},
		"имя с переводом строки":           {"PLATFORM_CI_X\nPLATFORM_CI_Y", "a"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "x.env")
			if err := WriteEnv(p, [][2]string{kv}); err == nil {
				t.Fatal("ошибки нет")
			}
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("файл создан: %v", err)
			}
		})
	}
}

func TestWriteEnvTooLarge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.env")
	if err := WriteEnv(p, [][2]string{{"PLATFORM_CI_X", strings.Repeat("a", MaxEnvSize)}}); err == nil {
		t.Fatal("ошибки нет")
	}
}

func TestRemove(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "a")
	if err := WriteFile(a, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := Remove(a, filepath.Join(d, "missing")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("файл не удалён")
	}
}
