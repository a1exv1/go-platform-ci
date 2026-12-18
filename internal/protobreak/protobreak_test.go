package protobreak

import (
	"errors"
	"strings"
	"testing"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
)

type fakeGit struct {
	prefix, cdup string
	files        map[string][]string
	err          error
	asked        []string
}

func (g *fakeGit) Prefix() (string, error) { return g.prefix, nil }
func (g *fakeGit) CdUp() (string, error)   { return g.cdup, nil }
func (g *fakeGit) Files(ref string) ([]string, error) {
	g.asked = append(g.asked, ref)
	return g.files[ref], g.err
}

func TestAgainst(t *testing.T) {
	proto := []string{"api/x.proto", "go.mod"}
	pr := cienv.Env{Host: "github", IsPR: true, BaseBranch: "develop"}
	cases := []struct {
		name, base, explicit string
		e                    cienv.Env
		git                  fakeGit
		want, skip           string
	}{
		{name: "явное значение", explicit: ".git#tag=v1", e: pr, want: ".git#tag=v1"},
		{
			name: "PR в подкаталоге", e: pr, git: fakeGit{prefix: "tests/s/", cdup: "../../", files: map[string][]string{"origin/develop": proto}},
			want: "../../.git#branch=origin/develop,subdir=tests/s",
		},
		{
			name: "MR GitLab в корне", e: cienv.Env{Host: "gitlab", IsPR: true, BaseBranch: "main"}, git: fakeGit{files: map[string][]string{"origin/main": proto}},
			want: ".git#branch=origin/main",
		},
		{
			name: "локально — ветка base", base: "main", e: cienv.Env{Host: "local"}, git: fakeGit{files: map[string][]string{"main": proto}},
			want: ".git#branch=main",
		},
		{name: "CI вне PR — пропуск", e: cienv.Env{Host: "github", Branch: "main"}, skip: "не в PR/MR"},
		{name: "нет .proto в базе — пропуск", e: pr, git: fakeGit{files: map[string][]string{"origin/develop": {"go.mod"}}}, skip: "нет .proto"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := c.git
			got, skip, err := Against(c.e, c.base, c.explicit, &g)
			if err != nil || got != c.want || (c.skip == "") != (skip == "") || (c.skip != "" && !strings.Contains(skip, c.skip)) {
				t.Fatalf("against %q, skip %q, err %v; want %q, %q", got, skip, err, c.want, c.skip)
			}
		})
	}
	if _, _, err := Against(cienv.Env{Host: "local"}, "main", "", &fakeGit{err: errors.New("unknown revision")}); err == nil {
		t.Fatal("ошибка git проглочена")
	}
}
