package lintreport

import (
	"fmt"
	"strings"
	"testing"
)

const sample = `[
{"description":"errcheck: Error return value of ` + "`os.Remove`" + ` is not checked","check_name":"errcheck","severity":"critical","fingerprint":"8A","location":{"path":"tests/m/b.go","lines":{"begin":6}}},
{"description":"revive: a | b\nc","check_name":"revive","location":{"path":"a.go","lines":{"begin":2}}}
]`

func TestParse(t *testing.T) {
	got, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := []Issue{
		{Path: "a.go", Line: 2, Linter: "revive", Text: "a | b\nc"},
		{Path: "tests/m/b.go", Line: 6, Linter: "errcheck", Text: "Error return value of `os.Remove` is not checked"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%+v", got)
	}
	if _, err := Parse([]byte("{")); err == nil {
		t.Fatal("битый JSON без ошибки")
	}
	if is, err := Parse([]byte("[]")); err != nil || len(is) != 0 {
		t.Fatalf("%v %v", is, err)
	}
}

func TestSummary(t *testing.T) {
	is, _ := Parse([]byte(sample))
	want := "## lint\n\nЗамечаний: 2.\n\n| Файл | Строка | Линтер | Замечание |\n|---|---|---|---|\n" +
		"| `a.go` | 2 | revive | a \\| b c |\n" +
		"| `tests/m/b.go` | 6 | errcheck | Error return value of `os.Remove` is not checked |\n"
	if got := Summary("lint", is, "r.json"); got != want {
		t.Fatalf("%q\nожидалось %q", got, want)
	}
	if got := Summary("lint", nil, "r.json"); got != "## lint\n\nЗамечаний нет.\n" {
		t.Fatalf("%q", got)
	}
}

func TestSummaryCap(t *testing.T) {
	is := make([]Issue, MaxSummaryRows+5)
	for i := range is {
		is[i] = Issue{Path: "a.go", Line: i + 1, Linter: "x", Text: "t"}
	}
	s := Summary("lint", is, ".ci-out/lint.codeclimate.json")
	if n := strings.Count(s, "| `a.go` |"); n != MaxSummaryRows {
		t.Fatalf("строк %d", n)
	}
	if !strings.Contains(s, "Замечаний: 1005.") || !strings.Contains(s, "И ещё 5 — полный список в .ci-out/lint.codeclimate.json") {
		t.Fatalf("хвост: %q", s[len(s)-200:])
	}
}
