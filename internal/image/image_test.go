package image

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a1exv1/go-platform-ci/internal/cienv"
	"github.com/a1exv1/go-platform-ci/internal/ciout"
)

type fakeGit struct{ describe, head string }

func (g fakeGit) Describe() string { return g.describe }
func (g fakeGit) Head() string     { return g.head }

const sha = "abcdef0123456789abcdef0123456789abcdef01"

func moduleDir(t *testing.T, cmds ...string) string {
	t.Helper()
	d := t.TempDir()
	for _, c := range cmds {
		if err := os.MkdirAll(filepath.Join(d, "cmd", c), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func opts(d string) Options {
	return Options{Dir: d, BuildinfoPackage: "example.com/m/buildinfo", BaseImage: "gcr.io/distroless/static-debian13:nonroot"}
}

var (
	gh    = cienv.Env{Host: "github", ServerURL: "https://github.com", Repository: "Owner/Repo", Branch: "main", SHA: sha, RegistryImage: "ghcr.io/owner/repo"}
	gl    = cienv.Env{Host: "gitlab", ServerURL: "https://gitlab.com", Repository: "g/p", Branch: "main", SHA: sha, RegistryImage: "registry.gitlab.com/g/p"}
	local = cienv.Env{Host: "local"}
)

func TestMainPackage(t *testing.T) {
	b, err := Plan(opts(moduleDir(t, "app")), local, fakeGit{})
	if err != nil || b.Main != "./cmd/app" {
		t.Fatalf("%q %v", b.Main, err)
	}
	for name, d := range map[string]string{"нет cmd": moduleDir(t), "два каталога": moduleDir(t, "a", "b")} {
		if _, err := Plan(opts(d), local, fakeGit{}); err == nil || !strings.Contains(err.Error(), "MAIN_PACKAGE") {
			t.Errorf("%s: %v", name, err)
		}
	}
	o := opts(moduleDir(t, "a", "b"))
	o.Main = "./cmd/a//"
	if b, err := Plan(o, local, fakeGit{}); err != nil || b.Main != "./cmd/a" || b.Args[len(b.Args)-1] != "./cmd/a" {
		t.Fatalf("слеш в конце: %q %v", b.Main, err)
	}
	for _, bad := range []string{"/", "./cmd/a'b", "./cmd/a\nb"} {
		o.Main = bad
		if _, err := Plan(o, local, fakeGit{}); err == nil {
			t.Errorf("MAIN_PACKAGE %q принят", bad)
		}
	}
}

func TestVersion(t *testing.T) {
	d := moduleDir(t, "app")
	cases := []struct {
		name string
		e    cienv.Env
		git  fakeGit
		want string
	}{
		{"тег", cienv.Env{Host: "github", Tag: "v1.2.3", SHA: sha}, fakeGit{}, "v1.2.3"},
		{"ветка", gh, fakeGit{}, "main-abcdef0"},
		{"ветка со слешем, решёткой и кириллицей", cienv.Env{Host: "gitlab", Branch: "feat/Кир#1", SHA: sha}, fakeGit{}, "feat-----1-abcdef0"},
		{"ветка из точек и дефисов", cienv.Env{Host: "github", Branch: ".-.", SHA: sha}, fakeGit{}, "build-abcdef0"},
		{"длинная ветка", cienv.Env{Host: "github", Branch: strings.Repeat("a", 300), SHA: sha}, fakeGit{}, strings.Repeat("a", 100) + "-abcdef0"},
		{"вне CI — git describe", local, fakeGit{describe: "v0.1.0-3-gabc-dirty", head: sha}, "v0.1.0-3-gabc-dirty"},
		{"вне CI без git", local, fakeGit{}, "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := Plan(opts(d), c.e, c.git)
			if err != nil || b.Version != c.want {
				t.Fatalf("%q %v, want %q", b.Version, err, c.want)
			}
			if !ciout.ValidValue(b.Version) || len(b.Version) > 128 {
				t.Fatalf("версия %q не годится в .env или длиннее 128", b.Version)
			}
			if !slices.Contains(b.Args, "--tags="+c.want) {
				t.Fatalf("нет --tags: %q", b.Args)
			}
		})
	}
	o := opts(d)
	o.Version = "bad version"
	if _, err := Plan(o, local, fakeGit{}); err == nil {
		t.Fatal("версия с пробелом принята")
	}
}

func TestRepository(t *testing.T) {
	d := moduleDir(t, "app")
	cases := []struct {
		name       string
		e          cienv.Env
		repo, nm   string
		push       bool
		want       string
		wantLocal  bool
		wantErrSub string
	}{
		{name: "github по умолчанию", e: gh, want: "ghcr.io/owner/repo", wantLocal: true},
		{name: "github с именем", e: gh, nm: "x/Y", want: "ghcr.io/owner/x/y", wantLocal: true},
		{name: "github публикация", e: gh, push: true, want: "ghcr.io/owner/repo"},
		{name: "gitlab по умолчанию", e: gl, want: "registry.gitlab.com/g/p", wantLocal: true},
		{name: "gitlab с именем", e: gl, nm: "svc", want: "registry.gitlab.com/g/p/svc", wantLocal: true},
		{name: "IMAGE_REPO перекрывает хостинг", e: gl, repo: "docker.io/me/svc", push: true, want: "docker.io/me/svc"},
		{name: "вне CI", e: local, want: "ko.local/app"},
		{name: "вне CI с именем", e: local, nm: "svc", want: "ko.local/svc"},
		{name: "вне CI публикация без IMAGE_REPO", e: local, push: true, wantErrSub: "IMAGE_REPO"},
		{name: "плохое имя", e: gh, nm: "a b", wantErrSub: "имя образа"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := opts(d)
			o.Repo, o.Name, o.Push = c.repo, c.nm, c.push
			b, err := Plan(o, c.e, fakeGit{})
			if c.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErrSub) {
					t.Fatalf("ошибка %v, want %q", err, c.wantErrSub)
				}
				return
			}
			if err != nil || b.Repo != c.want {
				t.Fatalf("%q %v, want %q", b.Repo, err, c.want)
			}
			if got := slices.Contains(b.Args, "--local"); got != c.wantLocal {
				t.Fatalf("--local = %v, want %v: %q", got, c.wantLocal, b.Args)
			}
			if !slices.Contains(b.Env, "KO_DOCKER_REPO="+c.want) {
				t.Fatalf("env %q", b.Env)
			}
		})
	}
}

func TestLabelsAndKoYAML(t *testing.T) {
	o := opts(moduleDir(t, "app"))
	o.KoArgs = []string{"--platform=linux/arm64"}
	b, err := Plan(o, gh, fakeGit{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"build", "--bare", "--local", "--tags=main-abcdef0",
		"--image-label=org.opencontainers.image.revision=" + sha,
		"--image-label=org.opencontainers.image.source=https://github.com/Owner/Repo",
		"--image-label=org.opencontainers.image.version=main-abcdef0",
		"--platform=linux/arm64", "./cmd/app",
	}
	if !slices.Equal(b.Args, want) {
		t.Fatalf("args\n%q\nwant\n%q", b.Args, want)
	}
	y := string(b.KoYAML)
	for _, s := range []string{"defaultBaseImage: gcr.io/distroless/static-debian13:nonroot", "main: './cmd/app'", "{{.Env.BUILDINFO_PACKAGE}}.version={{.Env.VERSION}}"} {
		if !strings.Contains(y, s) {
			t.Errorf("ko.yaml без %q:\n%s", s, y)
		}
	}
	if !slices.Contains(b.Env, "BUILDINFO_PACKAGE=example.com/m/buildinfo") || !slices.Contains(b.Env, "COMMIT="+sha) {
		t.Fatalf("env %q", b.Env)
	}
	l, _ := Plan(opts(moduleDir(t, "app")), local, fakeGit{head: sha})
	for _, a := range l.Args {
		if strings.Contains(a, "image.source") {
			t.Fatalf("вне CI метки source нет: %q", l.Args)
		}
	}
	if l.Commit != sha {
		t.Fatalf("коммит вне CI — HEAD: %q", l.Commit)
	}
	noBI := opts(moduleDir(t, "app"))
	noBI.BuildinfoPackage = ""
	if _, err := Plan(noBI, local, fakeGit{}); err == nil {
		t.Fatal("без BUILDINFO_PACKAGE ошибки нет")
	}
}

func TestParseRef(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	pub := Build{Repo: "ghcr.io/o/r", Push: true}
	for in, want := range map[string]string{
		"log\nghcr.io/o/r@" + digest + "\n":     "ghcr.io/o/r@" + digest,
		"ghcr.io/o/r:main-abc@" + digest:        "ghcr.io/o/r@" + digest,
		"ghcr.io/o/r:main-abc@" + digest + "\n": "ghcr.io/o/r@" + digest,
	} {
		if got, err := pub.ParseRef(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "ghcr.io/o/r:tag", "ghcr.io/other/r@" + digest, "ghcr.io/o/r@sha256:short"} {
		if _, err := pub.ParseRef(bad); err == nil {
			t.Errorf("%q принят", bad)
		}
	}
	loc := Build{Repo: "ko.local/app"}
	if got, err := loc.ParseRef("ko.local/app:" + strings.Repeat("b", 64)); err != nil || got != "ko.local/app:"+strings.Repeat("b", 64) {
		t.Fatalf("локальная: %q %v", got, err)
	}
	if _, err := loc.ParseRef("ko.local/app tag"); err == nil {
		t.Fatal("ссылка с пробелом принята")
	}
}
