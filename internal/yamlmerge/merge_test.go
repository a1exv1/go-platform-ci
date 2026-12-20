package yamlmerge

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func node(t *testing.T, s string) *yaml.Node {
	t.Helper()
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(s), &n); err != nil {
		t.Fatal(err)
	}
	return &n
}

func encode(t *testing.T, n *yaml.Node) string {
	t.Helper()
	b, err := yaml.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Семантика как у yq «. *+»: словари вглубь, списки дописываются, скаляр перекрывается.
func TestMergeSemantics(t *testing.T) {
	dst := node(t, "a:\n  b: 1\n  list: [x]\n  keep: k\nc: old\n")
	src := node(t, "a:\n  b: 2\n  list: [y, z]\n  new: n\nc: new\nd: [1]\n")
	if err := Merge(dst, src); err != nil {
		t.Fatal(err)
	}
	want := "a:\n    b: 2\n    list: [x, y, z]\n    keep: k\n    new: n\nc: new\nd: [1]\n"
	if got := encode(t, dst); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Списки дописываются как есть: повтор элемента остаётся повтором (дедупликации нет).
func TestMergeListsKeepDuplicates(t *testing.T) {
	dst := node(t, "l: [x, y]\n")
	if err := Merge(dst, node(t, "l: [y]\n")); err != nil {
		t.Fatal(err)
	}
	if got := encode(t, dst); got != "l: [x, y, y]\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMergeTypeChangeReplaces(t *testing.T) {
	dst := node(t, "a: {b: 1}\nl: [1]\n")
	src := node(t, "a: scalar\nl: {k: v}\n")
	if err := Merge(dst, src); err != nil {
		t.Fatal(err)
	}
	if got := encode(t, dst); !strings.Contains(got, "a: scalar") || !strings.Contains(got, "k: v") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestMergeEmptySrc(t *testing.T) {
	dst := node(t, "a: 1\n")
	if err := Merge(dst, node(t, "")); err != nil {
		t.Fatal(err)
	}
	if got := encode(t, dst); got != "a: 1\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMergeEmptyDst(t *testing.T) {
	var dst yaml.Node
	if err := Merge(&dst, node(t, "a: 1\n")); err != nil {
		t.Fatal(err)
	}
	if got := encode(t, &dst); got != "a: 1\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMergeRootNotMapping(t *testing.T) {
	if err := Merge(node(t, "a: 1\n"), node(t, "- x\n")); err == nil {
		t.Fatal("корень-список: ожидалась ошибка")
	}
}

func TestCommon(t *testing.T) {
	a := node(t, "rules:\n  x: {}\n  y: {}\n  z: {}\n")
	b := node(t, "rules:\n  z: {}\n  x: 1\n  w: {}\n")
	if got := Common(a, b, "rules"); !slices.Equal(got, []string{"x", "z"}) {
		t.Fatalf("got %v", got)
	}
	if got := Common(a, b, "missing"); got != nil {
		t.Fatalf("нет пути: got %v", got)
	}
	if got := Common(a, node(t, ""), "rules"); got != nil {
		t.Fatalf("пустой документ: got %v", got)
	}
}

func TestKeys(t *testing.T) {
	n := node(t, "a:\n  b:\n    k2: 1\n    k1: 2\n")
	if got := Keys(n, "a", "b"); !slices.Equal(got, []string{"k2", "k1"}) {
		t.Fatalf("got %v", got)
	}
	if got := Keys(n, "a", "b", "k1"); got != nil {
		t.Fatalf("скаляр: got %v", got)
	}
}

func TestLoad(t *testing.T) {
	if _, err := Load([]byte("a: [\n")); err == nil {
		t.Fatal("битый YAML: ожидалась ошибка")
	}
	if _, err := Load([]byte("- x\n")); err == nil {
		t.Fatal("корень-список: ожидалась ошибка")
	}
	n, err := Load([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := Root(n); r != nil || err != nil {
		t.Fatalf("пустой файл: %v %v", r, err)
	}
}

func TestFindNull(t *testing.T) {
	for in, want := range map[string]string{
		"a:\n  b: 1\n":      "",
		"a:\n  b:\n":        "a.b",
		"l: [1, ~]\n":       "l[1]",
		"deps:\n":           "deps",
		"a:\n  - x: null\n": "a[0].x",
	} {
		if got := FindNull(node(t, in), ""); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
