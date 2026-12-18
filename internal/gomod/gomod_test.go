package gomod

import "testing"

func TestModulePath(t *testing.T) {
	if m, err := ModulePath([]byte("// c\nmodule  \"example.com/x\" // y\n\ngo 1.26\n")); err != nil || m != "example.com/x" {
		t.Fatalf("m=%q err=%v", m, err)
	}
	if _, err := ModulePath([]byte("go 1.26\n")); err == nil {
		t.Fatal("нет module: ожидалась ошибка")
	}
}
