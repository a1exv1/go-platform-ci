package upgrade

import (
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	tests := []struct {
		name, yaml, latest string
		want               string // Result.String(); пусто — ожидается ошибка
		errFrag            string
	}{
		{"новее: v0.1.0 -> v0.2.0", "template: v0.1.0", "v0.2.0", "current=v0.1.0 latest=v0.2.0 upgrade=true", ""},
		{"равные версии", "template: v0.1.0", "v0.1.0", "current=v0.1.0 latest=v0.1.0 upgrade=false", ""},
		{"текущая новее", "template: v0.1.0", "v0.0.9", "current=v0.1.0 latest=v0.0.9 upgrade=false", ""},
		{"числовое сравнение: v0.10.0 новее v0.9.0", "template: v0.9.0", "v0.10.0", "current=v0.9.0 latest=v0.10.0 upgrade=true", ""},
		{"кавычки и комментарий", `template: "v1.2.3" # закреплённая версия`, "v1.2.4", "current=v1.2.3 latest=v1.2.4 upgrade=true", ""},
		{"поле среди других, одинарные кавычки", "module: example.com/x\ntemplate: 'v0.1.0'\nfeatures: []", "v0.1.1", "current=v0.1.0 latest=v0.1.1 upgrade=true", ""},
		{"таб перед комментарием", "template: v0.1.0\t# c", "v0.2.0", "current=v0.1.0 latest=v0.2.0 upgrade=true", ""},
		{"CRLF", "template: v0.1.0\r\n", "v0.2.0", "current=v0.1.0 latest=v0.2.0 upgrade=true", ""},
		{"нет поля template", "module: example.com/x", "v0.2.0", "", "нет верхнеуровневого поля template"},
		{"template:foo без пробела не поле", "template:foo", "v0.2.0", "", "нет верхнеуровневого поля template"},
		{"вложенное поле не считается", "  template: v0.1.0", "v0.2.0", "", "нет верхнеуровневого поля template"},
		{"неверная версия в файле", "template: main", "v0.2.0", "", "не вида vX.Y.Z"},
		{"неверная последняя версия", "template: v0.1.0", "v0.2", "", "не вида vX.Y.Z"},
		{"предрелиз не принимается", "template: v0.1.0", "v0.2.0-rc1", "", "не вида vX.Y.Z"},
		{"режим проверки одного файла", "template: v0.1.0", "", "current=v0.1.0", ""},
		{"режим проверки: нет поля", "module: x", "", "", "нет верхнеуровневого поля template"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Compare([]byte(tt.yaml), tt.latest)
			if tt.want == "" {
				if err == nil || !strings.Contains(err.Error(), tt.errFrag) {
					t.Fatalf("err = %v, want %q", err, tt.errFrag)
				}
				return
			}
			if err != nil || r.String() != tt.want {
				t.Fatalf("got %q, %v; want %q", r.String(), err, tt.want)
			}
		})
	}
}
