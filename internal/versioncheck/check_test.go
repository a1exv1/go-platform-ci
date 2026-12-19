package versioncheck

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const (
	repoURL   = "https://github.com/a1exv1/go-platform-ci"
	wf        = "a1exv1/go-platform-ci/.github/workflows/go-library.yml"
	tagSHA    = "1111111111111111111111111111111111111111"
	tagPeeled = "2222222222222222222222222222222222222222"
	mainSHA   = "3333333333333333333333333333333333333333"
)

// lsRemote — заглушка git ls-remote: аннотированный тег v0.1.0 и ветка main;
// печатает только запрошенные ссылки, адреса запросов копит в calls.
func lsRemote(calls *[]string) func(context.Context, string, ...string) (string, error) {
	known := map[string]string{
		"refs/tags/v0.1.0":    tagSHA,
		"refs/tags/v0.1.0^{}": tagPeeled,
		"refs/heads/main":     mainSHA,
	}
	return func(_ context.Context, url string, refs ...string) (string, error) {
		*calls = append(*calls, url)
		var b strings.Builder
		for _, r := range refs {
			if sha, ok := known[r]; ok {
				fmt.Fprintf(&b, "%s\t%s\n", sha, r)
			}
		}
		return b.String(), nil
	}
}

const lib = `version: "3"
includes:
  platform:
    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0
    flatten: true`

func inc(url string) string { return "version: \"3\"\nincludes:\n  go: " + url + "\n" }

func TestCheck(t *testing.T) {
	tests := []struct {
		name     string
		taskfile string
		ref, sha string
		caller   string
		allowed  []string
		code     int
		frag     string
	}{
		{"тег = ref", lib, wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают"},
		{"тег ≠ ref", lib, wf + "@refs/tags/v0.2.0", tagPeeled, "https://github.com/o/lib", nil, 1, "v0.2.0"},
		{"тег ≠ ref: в сообщении ref Taskfile", lib, wf + "@refs/tags/v0.2.0", tagPeeled, "https://github.com/o/lib", nil, 1, "v0.1.0"},
		{"include без ref", inc("https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml"), wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 2, "ref"},
		{
			"нет include", "version: \"3\"\n# taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\ntasks:\n  build:\n    cmds: [go build ./...]\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 2, "не найден",
		},
		{
			"ssh-форма git@host: и ssh://", "version: \"3\"\nincludes:\n  go:\n    taskfile: git@github.com:a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\n  service:\n    taskfile: \"ssh://git@github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0\"\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/svc", nil, 0, "версии совпадают",
		},
		{
			"ssh-форма git@host/ (короткая запись include)", inc("git@github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0"),
			wf + "@refs/tags/v0.2.0", tagPeeled, "https://github.com/o/lib", nil, 1, "v0.1.0",
		},
		{
			"ssh-форма, вызов по SHA", inc("git@github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0"),
			wf + "@refs/heads/main", tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают",
		},
		{
			"локальный include, тот же репозиторий", "version: \"3\"\nincludes:\n  go:\n    taskfile: ../../taskfiles/go.yml\n    flatten: true\n",
			wf + "@refs/pull/1/merge", mainSHA, repoURL, nil, 0, "локальный include, проверка пропущена",
		},
		{
			"локальный include, чужой репозиторий", "version: \"3\"\nincludes:\n  go:\n    taskfile: ../../taskfiles/go.yml\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 1, "локальный include",
		},
		{"вызов по SHA = SHA тега", lib, wf + "@" + tagPeeled, tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают"},
		{"вызов по ветке = SHA тега", lib, wf + "@refs/heads/feature", tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают"},
		{"вызов по SHA ≠ SHA тега", lib, wf + "@" + mainSHA, mainSHA, "https://github.com/o/lib", nil, 1, mainSHA},
		{
			"ref — ветка, SHA совпадает", inc("https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=main"),
			wf + "@refs/heads/main", mainSHA, "https://github.com/o/lib", nil, 0, "версии совпадают",
		},
		{
			"ref — SHA, совпадает", inc("https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=" + mainSHA),
			wf + "@refs/heads/main", mainSHA, "https://github.com/o/lib", nil, 0, "версии совпадают",
		},
		{
			"ref не найден ls-remote", inc("https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v9.9.9"),
			wf + "@refs/heads/main", mainSHA, "https://github.com/o/lib", nil, 1, "v9.9.9",
		},
		{
			"сервис: оба include с одним ref", "version: \"3\"\nincludes:\n  go:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\n  service:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.0\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/svc", nil, 0, "версии совпадают",
		},
		{
			"сервис: разные ref (v0.1.0)", "version: \"3\"\nincludes:\n  go:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\n  service:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.1\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/svc", nil, 1, "v0.1.0",
		},
		{
			"сервис: разные ref (v0.1.1)", "version: \"3\"\nincludes:\n  go:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\n  service:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/service.yml?ref=v0.1.1\n",
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/svc", nil, 1, "v0.1.1",
		},
		{
			"include из другого репозитория", inc("https://github.com/someone/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0"),
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 1, "someone/go-platform-ci",
		},
		// Новые: другой хост, параметры после ref, кавычки и комментарий.
		{
			"include с зеркала, зеркало в списке", inc("https://gitlab.com/g/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0"),
			wf + "@refs/tags/v0.2.0", tagPeeled, "https://gitlab.com/o/lib",
			[]string{repoURL, "https://gitlab.com/g/go-platform-ci"},
			0, "версии совпадают",
		},
		{
			"include с зеркала, зеркала нет в списке", inc("https://gitlab.com/g/go-platform-ci.git//taskfiles/go.yml?ref=v0.2.0"),
			wf + "@refs/tags/v0.2.0", tagPeeled, "https://gitlab.com/o/lib", nil, 1, repoURL,
		},
		{
			"ref и другие параметры", inc("https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0&depth=1"),
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают",
		},
		{
			"значение в кавычках и комментарий", inc(`"https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0" # ci`),
			wf + "@refs/tags/v0.1.0", tagPeeled, "https://github.com/o/lib", nil, 0, "версии совпадают",
		},
		{
			"ssh с портом на своём хосте", inc("ssh://git@gitlab.example.com:2222/g/go-platform-ci.git//taskfiles/go.yml?ref=v1.0.0"),
			wf + "@refs/tags/v1.0.0", tagPeeled, "https://gitlab.example.com/o/lib",
			[]string{"https://gitlab.example.com/g/go-platform-ci"},
			0, "версии совпадают",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			allowed := tt.allowed
			if allowed == nil {
				allowed = []string{repoURL}
			}
			msg, code := Check(context.Background(), Options{
				WorkflowRef: tt.ref, WorkflowSHA: tt.sha, AllowedRepos: allowed, CallerRepoURL: tt.caller,
				Taskfile: []byte(tt.taskfile), LsRemote: lsRemote(&calls),
			})
			if code != tt.code || !strings.Contains(msg, tt.frag) {
				t.Fatalf("код %d (want %d), сообщение %q (want %q)", code, tt.code, msg, tt.frag)
			}
		})
	}
}

func TestLsRemoteURL(t *testing.T) {
	for _, tc := range []struct{ include, want string }{
		{"git@github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0", "https://github.com/a1exv1/go-platform-ci.git"},
		{"https://gitlab.com/g/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0", "https://gitlab.com/g/go-platform-ci.git"},
	} {
		var calls []string
		Check(context.Background(), Options{
			WorkflowRef: wf + "@refs/heads/main", WorkflowSHA: tagPeeled,
			AllowedRepos: []string{repoURL, "https://gitlab.com/g/go-platform-ci"}, CallerRepoURL: "https://github.com/o/lib",
			Taskfile: []byte(inc(tc.include)), LsRemote: lsRemote(&calls),
		})
		if len(calls) != 1 || calls[0] != tc.want {
			t.Errorf("%s: ls-remote %q, want %q", tc.include, calls, tc.want)
		}
	}
}

func TestParseInclude(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Include
	}{
		{"https://github.com/A1exv1/Go-Platform-CI.git//taskfiles/go.yml?ref=v0.1.0", Include{Host: "github.com", Repo: "a1exv1/go-platform-ci", Ref: "v0.1.0"}},
		{"git@github.com:a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0", Include{Host: "github.com", Repo: "a1exv1/go-platform-ci", Ref: "v0.1.0"}},
		{"ssh://git@gitlab.example.com:2222/g/sub/r.git//taskfiles/go.yml?x=1&ref=v1.0.0", Include{Host: "gitlab.example.com", Repo: "g/sub/r", Ref: "v1.0.0"}},
		{"../../taskfiles/go.yml", Include{Local: true}},
	} {
		got, err := ParseInclude(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseInclude(%q) = %+v, %v; want %+v", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseInclude("https://example.com/taskfiles/go.yml?ref=v1.0.0"); err == nil {
		t.Error("адрес без //: ожидалась ошибка")
	}
}

func TestCheckYAMLForms(t *testing.T) {
	tests := []struct {
		name, taskfile string
		code           int
		frag           string
	}{
		{"flow-форма из шапки go.yml", "version: \"3\"\nincludes:\n  go: { taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0, flatten: true }\n", 0, "версии совпадают"},
		{"упоминание taskfiles в комментарии", "version: \"3\"\nincludes:\n  go:\n    taskfile: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0 # см. taskfiles/service.yml\n", 0, "версии совпадают"},
		{"чужой include не мешает", "version: \"3\"\nincludes:\n  other: ./other/Taskfile.yml\n  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.1.0\n", 0, "версии совпадают"},
		{"битый YAML", "includes: [\n", 2, "Taskfile"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			msg, code := Check(context.Background(), Options{
				WorkflowRef: wf + "@refs/tags/v0.1.0", WorkflowSHA: tagPeeled, AllowedRepos: []string{repoURL},
				CallerRepoURL: "https://github.com/o/lib", Taskfile: []byte(tt.taskfile), LsRemote: lsRemote(&calls),
			})
			if code != tt.code || !strings.Contains(msg, tt.frag) {
				t.Fatalf("код %d (want %d), %q", code, tt.code, msg)
			}
		})
	}
}

const (
	glWf    = "gitlab.com/a1exv1/go-platform-ci/go-library"
	mirror  = "https://gitlab.com/a1exv1/go-platform-ci"
	gh040   = "4444444444444444444444444444444444444444"
	taskTag = "version: \"3\"\nincludes:\n  go: https://github.com/a1exv1/go-platform-ci.git//taskfiles/go.yml?ref=v0.4.0\n"
)

func bothHosts() []string { return []string{repoURL, mirror} }

func TestCheckComponentRef(t *testing.T) {
	tests := []struct {
		name     string
		ref, sha string
		code     int
		frag     string
		lsCalls  int
	}{
		{"голый тег = ref", glWf + "@v0.4.0", gh040, 0, "версии совпадают", 0},
		{"голый тег ≠ ref", glWf + "@v0.3.0", gh040, 1, "v0.3.0", 0},
		{"SHA = SHA ref", glWf + "@" + tagPeeled, tagPeeled, 0, "версии совпадают", 1},
		{"ветка: SHA расходится", glWf + "@main", mainSHA, 1, "расходятся", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			tf := taskTag
			if strings.HasPrefix(tt.name, "SHA") || strings.HasPrefix(tt.name, "ветка") {
				tf = strings.ReplaceAll(taskTag, "v0.4.0", "v0.1.0")
			}
			msg, code := Check(context.Background(), Options{
				WorkflowRef: tt.ref, WorkflowSHA: tt.sha, AllowedRepos: bothHosts(),
				CallerRepoURL: "https://gitlab.com/o/lib", Taskfile: []byte(tf), LsRemote: lsRemote(&calls),
			})
			if code != tt.code || !strings.Contains(msg, tt.frag) || len(calls) != tt.lsCalls {
				t.Fatalf("код %d (want %d), сообщение %q (want %q), ls-remote %v", code, tt.code, msg, tt.frag, calls)
			}
			if len(calls) > 0 && calls[0] != "https://github.com/a1exv1/go-platform-ci.git" {
				t.Fatalf("ls-remote по %q, ожидался адрес github", calls[0])
			}
		})
	}
	t.Run("ветка main = SHA ветки в ref=main", func(t *testing.T) {
		var calls []string
		tf := strings.ReplaceAll(taskTag, "v0.4.0", "main")
		msg, code := Check(context.Background(), Options{
			WorkflowRef: glWf + "@main", WorkflowSHA: mainSHA, AllowedRepos: bothHosts(),
			CallerRepoURL: "https://gitlab.com/o/lib", Taskfile: []byte(tf), LsRemote: lsRemote(&calls),
		})
		if code != 0 || !strings.Contains(msg, "версии совпадают") {
			t.Fatalf("код %d, сообщение %q", code, msg)
		}
	})
}

func TestCheckAllowedBothHosts(t *testing.T) {
	run := func(tf string) (string, int) {
		var calls []string
		return Check(context.Background(), Options{
			WorkflowRef: glWf + "@v0.4.0", WorkflowSHA: gh040, AllowedRepos: bothHosts(),
			CallerRepoURL: "https://gitlab.com/o/lib", Taskfile: []byte(tf), LsRemote: lsRemote(&calls),
		})
	}
	if msg, code := run(taskTag); code != 0 {
		t.Fatalf("github-include из GitLab: код %d, %q", code, msg)
	}
	other := strings.ReplaceAll(taskTag, "github.com/a1exv1", "git.example.com/x")
	if msg, code := run(other); code != 1 || !strings.Contains(msg, "git.example.com/x/go-platform-ci") {
		t.Fatalf("чужой хост: код %d, %q", code, msg)
	}
}

func TestCheckLocalIncludeInMirror(t *testing.T) {
	var calls []string
	msg, code := Check(context.Background(), Options{
		WorkflowRef: glWf + "@v0.4.0", WorkflowSHA: gh040, AllowedRepos: bothHosts(), CallerRepoURL: mirror,
		Taskfile: []byte("version: \"3\"\nincludes:\n  go:\n    taskfile: ../../taskfiles/go.yml\n"), LsRemote: lsRemote(&calls),
	})
	if code != 0 || !strings.Contains(msg, "локальный include") {
		t.Fatalf("код %d, %q", code, msg)
	}
}
