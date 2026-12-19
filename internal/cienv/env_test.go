package cienv

import (
	"reflect"
	"strings"
	"testing"
)

func getenv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDetect(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want Env
	}{
		{
			name: "github: push в ветку",
			vars: map[string]string{
				"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r",
				"GITHUB_REF_TYPE": "branch", "GITHUB_REF_NAME": "main", "GITHUB_SHA": "abc", "GITHUB_EVENT_NAME": "push",
			},
			want: Env{Host: "github", ServerURL: "https://github.com", Repository: "o/r", Branch: "main", SHA: "abc", RegistryImage: "ghcr.io/o/r"},
		},
		{
			name: "github: тег",
			vars: map[string]string{
				"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r",
				"GITHUB_REF_TYPE": "tag", "GITHUB_REF_NAME": "v1.2.3", "GITHUB_SHA": "abc", "GITHUB_EVENT_NAME": "workflow_dispatch",
			},
			want: Env{Host: "github", ServerURL: "https://github.com", Repository: "o/r", Tag: "v1.2.3", SHA: "abc", RegistryImage: "ghcr.io/o/r"},
		},
		{
			name: "github: pull request",
			vars: map[string]string{
				"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r",
				"GITHUB_REF_TYPE": "branch", "GITHUB_REF_NAME": "7/merge", "GITHUB_SHA": "abc", "GITHUB_EVENT_NAME": "pull_request",
				"GITHUB_HEAD_REF": "feat/x", "GITHUB_BASE_REF": "main",
			},
			want: Env{Host: "github", ServerURL: "https://github.com", Repository: "o/r", Branch: "feat/x", SHA: "abc", IsPR: true, BaseBranch: "main", RegistryImage: "ghcr.io/o/r"},
		},
		{
			name: "github: владелец с заглавными — образ строчными",
			vars: map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "Owner/Repo", "GITHUB_REF_NAME": "main"},
			want: Env{Host: "github", Repository: "Owner/Repo", Branch: "main", RegistryImage: "ghcr.io/owner/repo"},
		},
		{
			name: "gitlab: ветка",
			vars: map[string]string{
				"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.com", "CI_PROJECT_PATH": "g/sub/p",
				"CI_COMMIT_BRANCH": "main", "CI_COMMIT_SHA": "def", "CI_REGISTRY_IMAGE": "registry.gitlab.com/g/sub/p",
			},
			want: Env{Host: "gitlab", ServerURL: "https://gitlab.com", Repository: "g/sub/p", Branch: "main", SHA: "def", RegistryImage: "registry.gitlab.com/g/sub/p"},
		},
		{
			name: "gitlab: тег",
			vars: map[string]string{
				"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.com", "CI_PROJECT_PATH": "g/p",
				"CI_COMMIT_TAG": "v0.2.0", "CI_COMMIT_SHA": "def",
			},
			want: Env{Host: "gitlab", ServerURL: "https://gitlab.com", Repository: "g/p", Tag: "v0.2.0", SHA: "def"},
		},
		{
			name: "gitlab: merge request",
			vars: map[string]string{
				"GITLAB_CI": "true", "CI_SERVER_URL": "https://gitlab.example.com", "CI_PROJECT_PATH": "g/p",
				"CI_COMMIT_SHA": "def", "CI_MERGE_REQUEST_IID": "5",
				"CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": "feat/y", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME": "main",
			},
			want: Env{Host: "gitlab", ServerURL: "https://gitlab.example.com", Repository: "g/p", Branch: "feat/y", SHA: "def", IsPR: true, BaseBranch: "main"},
		},
		{
			name: "локально",
			vars: map[string]string{},
			want: Env{Host: "local"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Detect(getenv(tt.vars)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Detect = %+v\nwant     %+v", got, tt.want)
			}
		})
	}
}

func TestRepoURL(t *testing.T) {
	e := Env{ServerURL: "https://github.com/", Repository: "o/r"}
	if got := e.RepoURL(); got != "https://github.com/o/r" {
		t.Fatalf("RepoURL = %q", got)
	}
	if got := (Env{}).RepoURL(); got != "" {
		t.Fatalf("пустое окружение: RepoURL = %q", got)
	}
}

func TestLines(t *testing.T) {
	e := Env{Host: "gitlab", ServerURL: "https://gitlab.com", Repository: "g/p", Branch: "feat/y", SHA: "def", IsPR: true, BaseBranch: "main"}
	want := []string{
		"PLATFORM_CI_HOST=gitlab", "PLATFORM_CI_SERVER_URL=https://gitlab.com", "PLATFORM_CI_REPOSITORY=g/p", "PLATFORM_CI_BRANCH=feat/y",
		"PLATFORM_CI_TAG=", "PLATFORM_CI_SHA=def", "PLATFORM_CI_IS_PR=true", "PLATFORM_CI_BASE_BRANCH=main",
		"PLATFORM_CI_REGISTRY_IMAGE=",
	}
	if got := e.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Lines = %q", got)
	}
}

// Ключи вывода — свой префикс: пространства CI_* (GitLab) и GITHUB_* (GitHub) принадлежат хостингам,
// а ключи попадут в dotenv-артефакты и $GITHUB_ENV (ci-2).
func TestLinesPrefix(t *testing.T) {
	for _, l := range (Env{}).Lines() {
		key, _, _ := strings.Cut(l, "=")
		for _, bad := range []string{"CI_", "GITLAB_", "GITHUB_"} {
			if strings.HasPrefix(key, bad) {
				t.Errorf("ключ %s в пространстве %s*", key, bad)
			}
		}
		if !strings.HasPrefix(key, "PLATFORM_CI_") {
			t.Errorf("ключ %s без префикса PLATFORM_CI_", key)
		}
	}
}

func TestErrorLine(t *testing.T) {
	gh := Env{Host: "github"}
	if got, want := gh.ErrorLine("release-check", "a\nb%"), "::error title=release-check::a%0Ab%25"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := gh.ErrorLine("a:b,c", "x"), "::error title=a%3Ab%2Cc::x"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, h := range []string{"gitlab", "local"} {
		if got := (Env{Host: h}).ErrorLine("x", "y"); got != "" {
			t.Fatalf("%s: %q", h, got)
		}
	}
}

func TestNoticeLine(t *testing.T) {
	if got := (Env{Host: "github"}).NoticeLine("p", "a\nb"); got != "::notice title=p::a%0Ab" {
		t.Fatalf("%q", got)
	}
	if got := (Env{Host: "gitlab"}).NoticeLine("p", "x"); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestErrorLineGitLab(t *testing.T) {
	e := Env{Host: "gitlab"}
	if got := e.ErrorLine("release-check", "a\nb"); got != "" {
		t.Fatalf("ErrorLine: %q", got)
	}
	if got := e.NoticeLine("release-check", "a\nb"); got != "" {
		t.Fatalf("NoticeLine: %q", got)
	}
}
