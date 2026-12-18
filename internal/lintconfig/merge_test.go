package lintconfig

import (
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

func TestMergeRootNotMapping(t *testing.T) {
	if err := Merge(node(t, "a: 1\n"), node(t, "- x\n")); err == nil {
		t.Fatal("корень-список: ожидалась ошибка")
	}
}
